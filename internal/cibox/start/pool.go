package start

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

const (
	scriptLimit  = 5 * time.Minute
	brokerWait   = 1
	poolWait     = 2
	agentPrivate = cibox.AgentKeyName
)

var markNames = []string{"TAILNET_IP", "CREDENTIALS_FILE", "AGENT_PUBLIC_KEY"}

// fill is the pool settings with the box's address, the credentials file's path and the agent's public key given.
func (r *run) fill(text, credentials, agentPublic string) (string, error) {
	return poolfile.Fill(text, markNames, map[string]string{"TAILNET_IP": r.ip, "CREDENTIALS_FILE": credentials, "AGENT_PUBLIC_KEY": agentPublic})
}

// installPool puts the pool's keys, settings and broker on the box (its programs, folders and services are the set-up's), starts the services, and
// brings the agent's and monitor's logins and the agent's ssh key down to this computer's credentials folder for the box. The broker's logins are made
// once: a second run would stop every earlier one.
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
	if err := r.put(ctx, path.Join(box.Pool.Dir, cibox.PoolConfigName), []byte(boxConfig), 0o640); err != nil {
		return err
	}
	env, err := r.poolEnv(p.pool)
	if err != nil {
		return err
	}
	if err := r.put(ctx, path.Join(box.Pool.Dir, "pool.env"), []byte(env), 0o600); err != nil {
		return err
	}
	url := fmt.Sprintf("nats://%s:%d", r.ip, box.Pool.BrokerPort)
	if err := r.put(ctx, path.Join(box.Pool.Dir, "cistore.toml"), []byte(cistoreConfig(box, p.keys, url, path.Join(box.Pool.Dir, brokerconf.DriverCred), true)), 0o644); err != nil {
		return err
	}
	if _, err := r.run(ctx, "make the broker's config and logins", "bash -s", []byte(brokerScript(box)), scriptLimit); err != nil {
		return err
	}
	if _, err := r.run(ctx, "place the job caller's login", "bash -s", []byte(placeCaller(box)), scriptLimit); err != nil {
		return err
	}
	s := box.Services
	start := restartProvision(box)
	if r.trial && p.program != nil {
		start = programSetUp(box, trialProgram, r.o.Target)
	}
	command := start + " && systemctl start " + s.Broker + " " + s.Pool + " " + s.Cistore + " " + s.Jobs + " " + s.NeedsYou
	if _, err := r.run(ctx, "start the pool's services", command, nil, provisionLimit); err != nil { // the files made as root become the daemon user's first
		return err
	}
	if err := r.keepLogins(ctx, p, agentPublic); err != nil {
		return err
	}
	if _, err := r.run(ctx, "remove the logins from the pool's folder", fmt.Sprintf("cd %s && rm -f agent.json monitor.json owner.json agent_ssh_key agent_ssh_key.pub", remote.Quote(box.Pool.Dir)), nil, sshLimit); err != nil {
		return err
	}
	r.say("pool installed on the box; this PC's logins are in %s", r.d.Folder)
	if !r.trial && r.d.DevPodSettings != nil {
		if found, err := r.d.DevPodSettings(ctx, r.d.Folder); err != nil {
			r.say("dev-pod machine file not written: %v", err)
		} else {
			r.say("dev-pod machine file: %s", found)
		}
	}
	return nil
}

// poolEnv is what the pool service reads: the providers' keys that are set, and nothing else.
func (r *run) poolEnv(text string) (string, error) {
	names, err := providerKeys(text)
	if err != nil {
		return "", err
	}
	var pairs []pair
	for _, n := range names {
		if v := r.d.Values.Get(n); v != "" {
			pairs = append(pairs, pair{n, v})
		}
	}
	return dump(pairs)
}

// keepLogins brings down what the box made for this computer, into the box's credentials folder (readable by this user only), and gives the daemon user
// its own pool login. The pod-pool program is not copied: the sweep that ends the pool needs none.
func (r *run) keepLogins(ctx context.Context, p plan, agentPublic string) error {
	box, folder := r.d.Box, r.d.Folder
	for _, f := range []struct{ name, onBox string }{
		{brokerconf.AgentCred, "agent.json"}, {brokerconf.MonitorCred, "monitor.json"}, {agentPrivate, agentPrivate},
	} {
		data, err := remote.Get(ctx, r.d.SSH, r.ip, path.Join(box.Pool.Dir, f.onBox))
		if err != nil {
			return err
		}
		if err := privatefile.Write(filepath.Join(folder, f.name), data); err != nil {
			return err
		}
	}
	local, err := r.fill(p.pool, filepath.ToSlash(filepath.Join(folder, brokerconf.MonitorCred)), agentPublic)
	if err != nil {
		return err
	}
	if err := privatefile.Write(filepath.Join(folder, cibox.PoolConfigName), []byte(local)); err != nil {
		return err
	}
	onBox, err := r.fill(p.pool, box.CredsDir()+"/"+brokerconf.AgentCred, agentPublic) // the daemon user's own copy: the pool is at the box's own address
	if err != nil {
		return err
	}
	if err := r.put(ctx, path.Join(box.CredsDir(), cibox.PoolConfigName), []byte(onBox), 0o600); err != nil {
		return err
	}
	if _, err := r.run(ctx, "give the daemon user its pool login", keepLogin(box), nil, sshLimit); err != nil {
		return err
	}
	if err := r.keepOptional(ctx, brokerconf.DriverCred, "no driver login on the box (the pinned pod-pool is older than cistore); cistore tokens are not available from this PC", func(data []byte) error {
		if err := privatefile.Write(filepath.Join(folder, brokerconf.DriverCred), data); err != nil {
			return err
		}
		text := cistoreConfig(box, p.keys, fmt.Sprintf("nats://%s:%d", r.ip, box.Pool.BrokerPort), filepath.ToSlash(filepath.Join(folder, brokerconf.DriverCred)), false)
		return privatefile.Write(filepath.Join(folder, "cistore.toml"), []byte(text))
	}); err != nil {
		return err
	}
	return r.keepOptional(ctx, brokerconf.OwnerCred, "no owner login on the box (the pinned pod-pool is older than needs-you); the list is not available from this PC", func(data []byte) error {
		return privatefile.Write(filepath.Join(folder, brokerconf.OwnerCred), data)
	})
}

// keepOptional brings a login down only when broker-config made one: an older pinned pod-pool makes none, and the start goes on.
func (r *run) keepOptional(ctx context.Context, name, missing string, keep func([]byte) error) error {
	file := path.Join(r.d.Box.Pool.Dir, name)
	res, err := r.d.SSH.Run(ctx, r.ip, "test -e "+remote.Quote(file), nil, sshLimit)
	if err != nil {
		return fmt.Errorf("could not look for %s on the box: %w", file, err)
	}
	if res.Code != 0 {
		r.say("%s", missing)
		return nil
	}
	data, err := remote.Get(ctx, r.d.SSH, r.ip, file)
	if err != nil {
		return err
	}
	return keep(data)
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
