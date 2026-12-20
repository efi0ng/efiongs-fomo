package start

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

const (
	cloneLimit     = 20 * time.Minute
	archiveLimit   = 5 * time.Minute
	provisionLimit = 25 * time.Minute
	putLimit       = 15 * time.Minute
	// trialProgram is where a trial's own set-up program is put: root's.
	trialProgram = "/root/ci-box-trial"
	tailChars    = 800
)

// put writes content at p on the box, whole and atomically, its folder made first: root's until the set-up gives it to its user.
func (r *run) put(ctx context.Context, p string, content []byte, mode os.FileMode) error {
	command := "mkdir -p " + remote.Quote(path.Dir(p)) + " && { " + remote.AtomicWrite(p, content, ownerRoot, ownerRoot, mode, nil) + "; }"
	res, err := r.d.SSH.Run(ctx, r.ip, command, content, putLimit)
	_, err = remote.Check("write "+p, res, err)
	return err
}

// run runs a command on the box; the box's output comes back beside the error, never in it.
func (r *run) run(ctx context.Context, op, command string, stdin []byte, limit time.Duration) (remote.Result, error) {
	res, err := r.d.SSH.Run(ctx, r.ip, command, stdin, limit)
	return remote.Check(op, res, err)
}

// showTail says the end of a box command's output: the set-up's and the clone's own words hold no value.
func (r *run) showTail(output string) {
	output = strings.TrimSpace(output)
	if len(output) > tailChars {
		output = output[len(output)-tailChars:]
	}
	if output != "" {
		r.say("the box said: %s", output)
	}
}

// setUp runs the project's set-up from the clone and says what the box said when it fails. A trial given a program of its own runs that instead.
func (r *run) setUp(ctx context.Context, trial bool, hasProgram bool) error {
	command := setUpCommand(r.d.Box, r.o.Target, trial)
	if hasProgram {
		command = programSetUp(r.d.Box, trialProgram, r.o.Target)
	}
	res, err := r.run(ctx, "set-up", command, nil, provisionLimit)
	if err != nil {
		r.showTail(res.Output)
	}
	return err
}

// install is the box's tree, then its set-up, then (a live box) the files it lives on: over Tailscale SSH. A trial box has the tree of its ref sent
// instead of cloned, so it has no deploy key and no git host, and is given only the pool's keys.
func (r *run) install(ctx context.Context, p plan) error {
	box, d := r.d.Box, r.d
	if r.trial {
		tree, err := d.Archive(ctx, p.ref)
		if err != nil {
			return fmt.Errorf("the tree of %s could not be archived", p.ref)
		}
		if _, err := r.run(ctx, "send the tree", "mkdir -p "+remote.Quote(box.Folders.App)+" && tar -x -C "+remote.Quote(box.Folders.App), tree, archiveLimit); err != nil {
			return err
		}
		secrets, err := r.secrets(box.Secrets.Trial, false)
		if err != nil {
			return err
		}
		if err := r.put(ctx, box.SecretsFile(), []byte(secrets), 0o600); err != nil {
			return err
		}
		if p.program != nil {
			if err := r.put(ctx, trialProgram, p.program, 0o755); err != nil {
				return err
			}
		}
		return r.setUp(ctx, true, p.program != nil)
	}
	if err := r.put(ctx, box.Landing.DeployKey, []byte(p.deployKey), 0o600); err != nil {
		return err
	}
	if err := r.put(ctx, box.KnownHosts(), []byte(box.Droplet.HostKey+"\n"), 0o644); err != nil {
		return err
	}
	res, err := d.SSH.Run(ctx, r.ip, cloneCommand(box, p.ref), []byte(cloneScript), cloneLimit)
	if err != nil {
		return fmt.Errorf("box setup: %w", err)
	}
	line := "box setup printed no summary"
	for _, l := range strings.Split(res.Output, "\n") {
		if strings.HasPrefix(l, "box cloned") {
			line = l
			break
		}
	}
	r.say("%s", line)
	if res.Code != 0 {
		r.showTail(res.Output)
		return fmt.Errorf("box setup failed (%d)", res.Code)
	}
	there, err := r.exists(ctx, box.SettingsFile()) // before the set-up makes an empty one
	if err != nil {
		return err
	}
	if err := r.setUp(ctx, false, false); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(p.deployKey))
	if err := r.put(ctx, box.Landing.DeployKeyProof, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
		return err
	}
	return r.putLiveFiles(ctx, p, there)
}

// exists is whether the box has the file (an empty one is the owner's choice).
func (r *run) exists(ctx context.Context, p string) (bool, error) {
	res, err := r.d.SSH.Run(ctx, r.ip, "test -e "+remote.Quote(p), nil, sshLimit)
	if err != nil {
		return false, fmt.Errorf("could not look for %s on the box: %w", p, err)
	}
	if res.Code != 0 && res.Code != 1 {
		return false, fmt.Errorf("could not look for %s on the box (exit %d)", p, res.Code)
	}
	return res.Code == 0, nil
}

// secrets is the secrets file's text: the named settings that are set, and for the live box the App's and the caretaker's key files at their places
// on the box.
func (r *run) secrets(names []string, live bool) (string, error) {
	box := r.d.Box
	var pairs []pair
	for _, n := range names {
		if v := r.d.Values.Get(n); v != "" {
			pairs = append(pairs, pair{n, v})
		}
	}
	if live {
		if r.d.Values.Get(box.Secrets.AppKeyFile) != "" {
			pairs = append(pairs, pair{box.Secrets.AppKeyFile, box.AppKey()})
		}
		if k := box.Secrets.CaretakerKeyFile; k != "" && r.d.Values.Get(k) != "" {
			pairs = append(pairs, pair{k, box.CaretakerKey()})
		}
	}
	return dump(pairs)
}

// putLiveFiles puts what only the live box has: the clone's .env that names its two files, its secrets, its settings where it has none yet (they are
// the box's own source of truth), the GitHub App's key, the optional caretaker's and pages' keys, and starts the daemon last, once everything it reads is there.
func (r *run) putLiveFiles(ctx context.Context, p plan, settingsThere bool) error {
	box := r.d.Box
	env := fmt.Sprintf("%s=%s\n%s=%s\n", cibox.SecretsPointer, box.SecretsFile(), cibox.SettingsPointer, box.SettingsFile())
	if err := r.put(ctx, box.EnvFile(), []byte(env), 0o600); err != nil {
		return err
	}
	secrets, err := r.secrets(box.Secrets.Box, true)
	if err != nil {
		return err
	}
	if err := r.put(ctx, box.SecretsFile(), []byte(secrets), 0o600); err != nil {
		return err
	}
	if !settingsThere {
		var pairs []pair
		for _, n := range box.Names.Box {
			if v := r.d.Values.Get(n); v != "" {
				pairs = append(pairs, pair{n, v})
			}
		}
		text, err := dump(pairs)
		if err != nil {
			return err
		}
		if err := r.put(ctx, box.SettingsFile(), []byte(text), 0o600); err != nil {
			return err
		}
	}
	if err := r.put(ctx, box.AppKey(), []byte(p.appKey), 0o600); err != nil {
		return err
	}
	if err := r.putOptionalKey(ctx, box.Secrets.CaretakerKeyFile, box.CaretakerKey(), "the map audit will not run", false); err != nil {
		return err
	}
	if box.Pages != nil {
		if err := r.putOptionalKey(ctx, box.Pages.KeyFileSecret, box.Pages.Key(), "the pages will not run", true); err != nil {
			return err
		}
	}
	_, err = r.run(ctx, "start the daemon", restartProvision(box)+" && systemctl start "+box.Services.Daemon, nil, provisionLimit) // the files just put there become the daemon user's first
	return err
}

// putOptionalKey sends the key file the computer's setting names, only when it names one that exists; without it the part it serves is off. A pages
// key that cannot be sent never stops the start (a failed start destroys the box).
func (r *run) putOptionalKey(ctx context.Context, setting, onBox, off string, soft bool) error {
	if setting == "" {
		return nil
	}
	file := r.d.Values.Get(setting)
	if file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		r.say("%s names %s, which is missing: %s", setting, file, off)
		return nil
	}
	if err := r.put(ctx, onBox, []byte(lf(string(data))), 0o600); err != nil {
		if soft {
			r.say("the pages key could not be sent (%v): the pages stay off", err)
			return nil
		}
		return err
	}
	return nil
}
