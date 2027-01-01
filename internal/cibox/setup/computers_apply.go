package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

// listed is one file a list changes, with what it takes to put it back.
type listed struct {
	path     string
	spec     Spec // the file's own owner, group and mode, or those of a file that is new
	old      []byte
	found    bool
	new      string
	optional bool
}

// change is a list's files written and the services restarted on them.
type change struct {
	files    []listed
	services []string
}

// specOf is the owner, group and mode a file has.
func specOf(h Host, path string) (Spec, error) {
	code, out := h.Run([]string{"stat", "-c", "%U:%G %a", path})
	who, mode, ok := strings.Cut(strings.TrimSpace(out), " ")
	owner, group, both := strings.Cut(who, ":")
	bits, err := strconv.ParseUint(mode, 8, 32)
	if code != 0 || !ok || !both || err != nil {
		return Spec{}, fmt.Errorf("the owner and mode of %s cannot be read; nothing was changed", path)
	}
	return Spec{Owner: owner, Group: group, Mode: fs.FileMode(bits)}, nil
}

// applyList writes the list's files and restarts what reads them. A failure puts the old ones back.
func applyList(box *cibox.Box, h Host, list computers.List, text []byte) (change, error) {
	l := layout{box}
	c := change{files: []listed{
		{path: cibox.ComputersCopy, spec: Spec{Mode: 0o600}, new: string(text), optional: true},
		{path: l.poolConfig()},
		{path: l.pool(brokerconf.ConfigFile)},
	}}
	var err error
	for i := range c.files {
		f := &c.files[i]
		if f.old, f.found, err = read(h, f.path); err != nil {
			return c, fmt.Errorf("%s cannot be read; nothing was changed", f.path)
		}
		switch {
		case f.found:
			if f.spec, err = specOf(h, f.path); err != nil {
				return c, err
			}
		case !f.optional:
			return c, fmt.Errorf("%s is not there; nothing was changed", f.path)
		}
	}
	had, err := computers.Parse(c.files[0].old)
	if err != nil {
		return c, fmt.Errorf("%s cannot be read; nothing was changed", cibox.ComputersCopy)
	}
	pool, conf := &c.files[1], &c.files[2]
	current, err := readPool(string(pool.old))
	if err != nil || current.Rental == nil || len(current.Rental.PublicKeys) == 0 {
		return c, fmt.Errorf("%s has no agent key to keep; nothing was changed", pool.path)
	}
	if pool.new, err = poolfile.WithPublicKeys(string(pool.old), cibox.PoolKeys(current.Rental.PublicKeys, had, list)); err != nil {
		return c, fmt.Errorf("%w; nothing was changed", err)
	}
	if _, err := readPool(pool.new); err != nil {
		return c, errors.New("the pool settings could not be made; nothing was changed")
	}
	if conf.new, err = brokerconf.Rewrite(string(conf.old), current.Broker, list); err != nil {
		return c, fmt.Errorf("%w; nothing was changed", err)
	}
	if err := checkBrokerConfig(l, h, conf.new, conf.spec); err != nil {
		return c, err
	}
	// Those running now are those that must run after: the broker's restart takes the services bound to it down with it.
	c.services = []string{box.Services.Broker}
	for _, s := range []string{box.Services.Pool, box.Services.Cistore, box.Services.Jobs, box.Services.NeedsYou} {
		switch code, _ := h.Run([]string{systemctl, "is-active", "--quiet", s + ".service"}); code {
		case 0:
			c.services = append(c.services, s)
		case 3, 4: // not running, or no such service
		default:
			return c, fmt.Errorf("cannot tell whether %s runs; nothing was changed", s)
		}
	}
	var failed error
	for _, f := range c.files {
		if err := h.Write(f.path, []byte(f.new), f.spec); err != nil {
			failed = fmt.Errorf("%s could not be written", f.path)
			break
		}
	}
	if failed == nil {
		failed = restart(h, c.services)
	}
	if failed == nil {
		return c, nil
	}
	if err := c.undo(box, h); err != nil {
		return c, fmt.Errorf("%w, and %w", failed, err)
	}
	return c, fmt.Errorf("%w; the old files are back and %s run", failed, strings.Join(c.services, ", "))
}

// undo puts the old files back and restarts the services on them.
func (c change) undo(box *cibox.Box, h Host) error {
	var back []string
	for _, f := range c.files {
		if !f.found {
			if sh(h, "rm", "-f", f.path) != nil {
				back = append(back, f.path)
			}
		} else if h.Write(f.path, f.old, f.spec) != nil {
			back = append(back, f.path)
		}
	}
	if len(back) > 0 { // a restart would run on files that do not belong together
		return fmt.Errorf("%s could not be put back: the box needs a look by hand", strings.Join(back, ", "))
	}
	if err := restart(h, c.services); err != nil {
		return fmt.Errorf("the old files are back, but %w", err)
	}
	return nil
}

// checkBrokerConfig has nats-server read the config before it takes the old one's place. Its output is not shown: it can
// quote a line of the config.
func checkBrokerConfig(l layout, h Host, text string, spec Spec) error {
	staged := l.pool(brokerconf.ConfigFile + ".new")
	if err := h.Write(staged, []byte(text), spec); err != nil {
		return errors.New("the broker's new config could not be written; nothing was changed")
	}
	code, _ := h.Run([]string{l.Program("nats-server"), "-t", "-c", staged})
	removed := sh(h, "rm", "-f", staged)
	if code != 0 {
		return errors.New("nats-server refuses the new config; nothing was changed")
	}
	if removed != nil {
		return errors.New("the staged config could not be removed; nothing was changed")
	}
	return nil
}

// restart restarts the broker, the first of services, then starts the rest and waits until all have stayed up.
func restart(h Host, services []string) error {
	code, _ := h.Run([]string{systemctl, "restart", services[0] + ".service"})
	if code != 0 {
		return fmt.Errorf("%s did not restart", services[0])
	}
	for _, s := range services[1:] { // one that fails here may still come back: settled says
		h.Run([]string{systemctl, "start", s + ".service"})
	}
	return settled(h, services)
}

// settled waits until every service is up at two looks in a row: one that fails as it starts is "active" for a moment.
// One started before the broker answers ends, and systemd starts it again 10 seconds later, so one look says too little.
func settled(h Host, services []string) error {
	down, up := "", 0
	for range settleLooks {
		h.Sleep(settleWait)
		i := slices.IndexFunc(services, func(s string) bool { return !active(h, s) })
		if i >= 0 {
			down, up = services[i], 0
			continue
		}
		if up++; up == 2 {
			return nil
		}
	}
	return fmt.Errorf("%s did not come up and stay up in time", down)
}
