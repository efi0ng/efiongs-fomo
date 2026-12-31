package setup

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	landingdaemon "github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// What a running central Droplet does with a new list of computers, for `ci-box box push`: it holds the landing daemon
// back, gives the broker and the pool the list's keys, restarts them, and starts the daemon again whatever happened.
// Nothing here says or returns a line of the broker's config, which holds every password.

// holdMark is what the daemon's stop file holds when a push made it: another's request is left alone.
const holdMark = "box push\n"

const (
	holdWait   = 2 * time.Minute
	holdPause  = 5 * time.Second
	settleWait = 5 * time.Second
)

// computersCopy is the list the box has; a box that was given none has none.
func computersCopy(h Host) (computers.List, error) {
	text, found, err := read(h, cibox.ComputersCopy)
	if err != nil || !found {
		return nil, err
	}
	return computers.Parse(text)
}

func (l layout) stopFile() string { return path.Join(l.Folders.Daemon, landingdaemon.StopName) }

// hasDaemon is whether the box has the landing daemon's service: a plain trial box, or one not set up whole, has none.
func (l layout) hasDaemon(h Host) (bool, error) {
	_, found, err := read(h, l.unit(l.Services.Daemon))
	return found, err
}

func active(h Host, service string) bool {
	code, _ := h.Run([]string{systemctl, "is-active", "--quiet", service + ".service"})
	return code == 0
}

// HoldDaemon asks the landing daemon to start nothing more and waits until it has ended. When it does not end in time, or
// another stop is under way, the daemon is left to run and the error says so.
func HoldDaemon(box *cibox.Box, h Host) error {
	l := layout{box}
	has, err := l.hasDaemon(h)
	if err != nil || !has {
		return err
	}
	was, found, err := read(h, l.stopFile())
	if err != nil {
		return err
	}
	if found && string(was) != holdMark {
		return fmt.Errorf("a stop of this box is under way (%s); nothing was changed", l.stopFile())
	}
	if err := h.Write(l.stopFile(), []byte(holdMark), Spec{Owner: l.ci(), Group: l.ci(), Mode: 0o644}); err != nil {
		return errors.New("the landing daemon could not be asked to wait; nothing was changed")
	}
	for until := h.Now().Add(holdWait); active(h, box.Services.Daemon); h.Sleep(holdPause) {
		if !h.Now().Before(until) {
			return errors.Join(errors.New("the landing daemon is still finishing a job; nothing was changed, try again when it is done"), ReleaseDaemon(box, h))
		}
	}
	h.Say("the landing daemon waits")
	return nil
}

// ReleaseDaemon takes back a push's own request and starts the landing daemon, which ends with exit 0 on a stop and so is
// not started again by systemd. It says that the daemon runs.
func ReleaseDaemon(box *cibox.Box, h Host) error {
	l := layout{box}
	has, err := l.hasDaemon(h)
	if err != nil {
		return err
	}
	if !has {
		h.Say("this box has no landing daemon")
		return nil
	}
	was, found, err := read(h, l.stopFile())
	if err != nil {
		return err
	}
	if found {
		if string(was) != holdMark {
			return fmt.Errorf("another stop's request is there (%s): the landing daemon is left as it is", l.stopFile())
		}
		if err := sh(h, "rm", "-f", l.stopFile()); err != nil {
			return fmt.Errorf("the landing daemon is NOT running: remove %s and run `systemctl start %s` on the box", l.stopFile(), box.Services.Daemon)
		}
	}
	code, _ := h.Run([]string{systemctl, "start", box.Services.Daemon + ".service"})
	if code != 0 || !active(h, box.Services.Daemon) {
		return fmt.Errorf("the landing daemon is NOT running: run `systemctl start %s` on the box, `journalctl -u %s` says why", box.Services.Daemon, box.Services.Daemon)
	}
	h.Say("the landing daemon runs")
	return nil
}

// ApplyComputers makes the running box take the list of computers: the broker's config gets their keys beside every login
// it has, the pool their ssh keys, and both restart. A failure puts the old files back and restarts them. Either way the
// landing daemon is started again.
func ApplyComputers(box *cibox.Box, h Host, text []byte) error {
	err := applyComputers(box, h, text)
	return errors.Join(err, ReleaseDaemon(box, h))
}

func applyComputers(box *cibox.Box, h Host, text []byte) error {
	l := layout{box}
	list, err := computers.Parse(text)
	if err != nil {
		return fmt.Errorf("the list of computers was not taken: %w", err)
	}
	if len(list) == 0 {
		return errors.New("the list names no computer: it was not taken, as it would lock every computer out")
	}
	ci := l.ci()
	files := []struct {
		path       string
		spec       Spec
		old        []byte
		found      bool
		new        string
		putIfThere bool
	}{
		{path: cibox.ComputersCopy, spec: Spec{Mode: 0o600}, new: string(text)},
		{path: l.poolConfig(), spec: Spec{Owner: ci, Group: ci, Mode: 0o640}},
		{path: l.pool(brokerconf.ConfigFile), spec: Spec{Owner: ci, Group: l.poolGroup(), Mode: 0o640}},
	}
	for i := range files {
		f := &files[i]
		if f.old, f.found, err = read(h, f.path); err != nil {
			return fmt.Errorf("%s cannot be read; nothing was changed", f.path)
		}
		if !f.found && f.path != cibox.ComputersCopy {
			return fmt.Errorf("%s is not there; nothing was changed", f.path)
		}
	}
	current, err := readPool(string(files[1].old))
	if err != nil || current.Rental == nil || len(current.Rental.PublicKeys) == 0 {
		return fmt.Errorf("%s has no agent key to keep; nothing was changed", files[1].path)
	}
	if files[1].new, err = poolfile.WithPublicKeys(string(files[1].old), cibox.PoolKeys(current.Rental.PublicKeys, list)); err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	if _, err := readPool(files[1].new); err != nil {
		return errors.New("the pool settings could not be made; nothing was changed")
	}
	if files[2].new, err = brokerconf.Rewrite(string(files[2].old), current.Broker, list); err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	if err := checkBrokerConfig(l, h, files[2].new, files[2].spec); err != nil {
		return err
	}
	// Those running now are those that must run after: the broker's restart takes the services bound to it down with it.
	services := []string{box.Services.Broker}
	for _, s := range []string{box.Services.Pool, box.Services.Cistore, box.Services.Jobs, box.Services.NeedsYou} {
		if active(h, s) {
			services = append(services, s)
		}
	}
	var failed error
	for _, f := range files {
		if err := h.Write(f.path, []byte(f.new), f.spec); err != nil {
			failed = fmt.Errorf("%s could not be written", f.path)
			break
		}
	}
	if failed == nil {
		failed = restart(h, services)
	}
	if failed == nil {
		h.Say(fmt.Sprintf("the broker takes the keys of %s; %s restarted", strings.Join(names(list), ", "), strings.Join(services, ", ")))
		return nil
	}
	var back []string
	for _, f := range files {
		if !f.found {
			if sh(h, "rm", "-f", f.path) != nil {
				back = append(back, f.path)
			}
		} else if h.Write(f.path, f.old, f.spec) != nil {
			back = append(back, f.path)
		}
	}
	err = restart(h, services)
	switch {
	case len(back) > 0:
		return fmt.Errorf("%v, and %s could not be put back: the box needs a look by hand", failed, strings.Join(back, ", "))
	case err != nil:
		return fmt.Errorf("%v; the old files are back, but %v", failed, err)
	}
	return fmt.Errorf("%v; the old files are back and %s run", failed, strings.Join(services, ", "))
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

// restart restarts the broker, the first of services, then starts the rest and checks that each still runs a little later:
// a service that fails as it starts is still "active" at once.
func restart(h Host, services []string) error {
	code, _ := h.Run([]string{systemctl, "restart", services[0] + ".service"})
	if code != 0 {
		return fmt.Errorf("%s did not restart", services[0])
	}
	for _, s := range services[1:] {
		if code, _ := h.Run([]string{systemctl, "start", s + ".service"}); code != 0 {
			return fmt.Errorf("%s did not start", s)
		}
	}
	h.Sleep(settleWait)
	for _, s := range services {
		if !active(h, s) {
			return fmt.Errorf("%s does not stay up", s)
		}
	}
	return nil
}

func names(list computers.List) []string { return list.Missing(nil) }
