package start

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
)

const (
	scriptLimit = 5 * time.Minute
	brokerWait  = 1
	poolWait    = 2
)

var markNames = []string{"TAILNET_IP", "TAILNET_NAME", "CREDENTIALS_FILE", "AGENT_PUBLIC_KEY"}

// brokerURL is what every client of the box's broker is given: its tailnet name, which outlives a new address.
func (r *run) brokerURL(port int) string { return fmt.Sprintf("nats://%s:%d", r.dns, port) }

// fill is the pool settings with the box's address and name, the credentials file's path and the agent's public key given.
func (r *run) fill(text, credentials, agentPublic string) (string, error) {
	return poolfile.Fill(text, markNames, map[string]string{"TAILNET_IP": r.ip, "TAILNET_NAME": r.dns, "CREDENTIALS_FILE": credentials, "AGENT_PUBLIC_KEY": agentPublic})
}

// installPool puts the pool's keys, settings and broker on the box (its programs, folders and services are the set-up's), starts the services, and
// writes this computer's files for the box. The broker's logins are made once: a second run would stop every earlier one.
func (r *run) installPool(ctx context.Context, p plan) error {
	box := r.d.Box
	res, err := r.run(ctx, "make the pool's keys", "bash -s", []byte(keysScript(box.Pool.Dir)), scriptLimit)
	if err != nil {
		return err
	}
	lines := splitLines(res.Output)
	if len(lines) == 0 {
		return errors.New("the pool's keys: the agent's public key was not printed")
	}
	agentPublic := lines[len(lines)-1]
	boxConfig, err := r.fill(p.pool, path.Join(box.Pool.Dir, "pool.json"), agentPublic)
	if err != nil {
		return err
	}
	if len(p.computers) > 0 { // before the broker's config is made and the set-up reads the pool file: both take their keys
		if boxConfig, err = poolfile.WithPublicKeys(boxConfig, cibox.PoolKeys([]string{agentPublic}, nil, p.computers)); err != nil {
			return err
		}
		text, err := p.computers.Text()
		if err != nil {
			return err
		}
		if err := r.put(ctx, cibox.ComputersCopy, []byte(text), 0o600); err != nil {
			return err
		}
	}
	if err := r.put(ctx, path.Join(box.Pool.Dir, cibox.PoolConfigName), []byte(boxConfig), 0o640); err != nil {
		return err
	}
	env, err := poolfile.Env(box, r.d.Values.Get, p.pool)
	if err != nil {
		return err
	}
	if err := r.put(ctx, box.PoolEnvFile(), []byte(env), 0o600); err != nil {
		return err
	}
	url := r.brokerURL(box.Pool.BrokerPort)
	if err := r.put(ctx, path.Join(box.Pool.Dir, "cistore.toml"), []byte(cistoreConfig(box, p.keys, url, path.Join(box.Pool.Dir, brokerconf.DriverCred), true)), 0o644); err != nil {
		return err
	}
	if _, err := r.run(ctx, "make the broker's config and logins", "bash -s", []byte(brokerScript(box, len(p.computers) > 0)), scriptLimit); err != nil {
		return err
	}
	if _, err := r.run(ctx, "place the job caller's login", "bash -s", []byte(placeCaller(box)), scriptLimit); err != nil {
		return err
	}
	if err := r.setUpUnderService(ctx); err != nil { // the files made as root become the daemon user's first
		return err
	}
	if _, err := r.run(ctx, "start the pool's services", "systemctl start "+strings.Join(poolUnits(box), " "), nil, scriptLimit); err != nil {
		r.showUnits(ctx, poolUnits(box))
		return err
	}
	if err := r.keepFiles(ctx, p, agentPublic); err != nil {
		return err
	}
	r.say("pool installed on the box; this PC's files for it are in %s, and it signs in with its own keys", r.d.Folder)
	if !r.trial && r.d.DevPodSettings != nil {
		if found, err := r.d.DevPodSettings(ctx, r.d.Folder); err != nil {
			r.say("dev-pod machine file not written: %v", err)
		} else {
			r.say("dev-pod machine file: %s", found)
		}
	}
	return nil
}

// reached is whether this computer reaches the broker and the pool then answers its listing, in the words of today's.
func (r *run) reached(ctx context.Context, ip string) error {
	port := r.d.Box.Pool.BrokerPort
	if err := r.wait(ctx, "the broker answering on the tailnet", brokerWait, 5*time.Second, func() (bool, error) { return r.d.TCP(ctx, ip, port), ctx.Err() }); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("this PC does not reach the broker at %s:%d over the tailnet: the tailnet policy needs a grant from this PC's user to the box's tag on tcp:%d", ip, port, port)
	}
	if err := r.wait(ctx, "the pool answering its listing", poolWait, 5*time.Second, func() (bool, error) {
		_, err := r.d.Pool(r.d.Folder).List(ctx)
		return err == nil, ctx.Err()
	}); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("the broker answers but the pool does not; see `journalctl -u %s` on the box", r.d.Box.Services.Pool)
	}
	return nil
}

func splitLines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
