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

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

const (
	cloneLimit     = 20 * time.Minute
	archiveLimit   = 5 * time.Minute
	provisionLimit = 25 * time.Minute
	putLimit       = 15 * time.Minute
	tailChars      = 800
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
	if output = tailOf(output); output != "" {
		r.say("the box said: %s", output)
	}
}

// tailOf is the last tailChars characters of a box command's output.
func tailOf(output string) string {
	output = strings.TrimSpace(output)
	if len(output) > tailChars {
		output = output[len(output)-tailChars:]
	}
	return output
}

// putHostFile makes the daemon user a Factory host before the project's script places the package for it: no package line, so
// the user takes the Factory's range. The set-up writes it again as the user's own (and keeps one that is there).
func (r *run) putHostFile(ctx context.Context) error {
	text, err := agentconf.Host{}.Text()
	if err != nil {
		return err
	}
	return r.put(ctx, r.d.Box.HostFile(), []byte(text), 0o644)
}

// setUp runs the set-up (the project's own script from the clone, a central Droplet's provisioning) and says what the box
// said when it fails.
func (r *run) setUp(ctx context.Context, p plan, trial bool) error {
	command, stdin := "", []byte(nil)
	if r.d.Box.FactorySetUp() {
		if err := r.put(ctx, path.Join(r.d.Box.Folders.App, "factory.toml"), []byte(cibox.CentralFactoryToml), 0o644); err != nil {
			return err
		}
		command, stdin = "bash -s", []byte(centralSetUp(r.d.Box, trial, p.launcherURL, p.launcherSHA))
	} else {
		command = setUpCommand(r.d.Box, r.o.Target, trial)
	}
	res, err := r.run(ctx, "set-up", command, stdin, provisionLimit)
	if err != nil {
		r.showTail(res.Output)
	}
	return err
}

// sendTree puts the tree of ref on a trial box.
func (r *run) sendTree(ctx context.Context, ref string) error {
	tree, err := r.d.Archive(ctx, ref)
	if err != nil {
		return fmt.Errorf("the tree of %s could not be archived", ref)
	}
	return r.unpack(ctx, r.d.Box.Folders.App, tree)
}

// unpack puts the files of a tar in dir on the box.
func (r *run) unpack(ctx context.Context, dir string, tree []byte) error {
	app := remote.Quote(dir)
	_, err := r.run(ctx, "send the tree", "mkdir -p "+app+" && tar -x -C "+app, tree, archiveLimit)
	return err
}

// clone clones the project into dir on a live box over the deploy key already there.
func (r *run) clone(ctx context.Context, ref, dir string) error {
	res, err := r.d.SSH.Run(ctx, r.ip, cloneCommand(r.d.Box, ref, dir), []byte(cloneScript), cloneLimit)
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
	return nil
}

// install is the box's tree, then its set-up, then (a live box, or a trial that serves) the files it lives on: over Tailscale SSH. A plain trial box
// has the tree of its ref sent instead of cloned, so it has no deploy key and no git host, and is given only the pool's keys. A central Droplet gets its
// box file in place of a tree.
func (r *run) install(ctx context.Context, p plan) error {
	box := r.d.Box
	if !r.keyed() {
		var err error
		if box.Central != nil {
			err = r.putBoxFile(ctx)
		} else {
			err = r.sendTree(ctx, p.ref)
		}
		if err != nil {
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
			if err := r.put(ctx, cibox.TrialProgram, p.program, 0o755); err != nil {
				return err
			}
		}
		if err := r.putHostFile(ctx); err != nil {
			return err
		}
		return r.setUp(ctx, p, true)
	}
	err := r.putKeys(ctx, p)
	if err != nil {
		return err
	}
	if box.Central != nil {
		err = r.putBoxFile(ctx)
	} else {
		err = r.clone(ctx, p.ref, box.Folders.App)
	}
	if err != nil {
		return err
	}
	there, err := r.exists(ctx, box.SettingsFile()) // before the set-up makes an empty one
	if err != nil {
		return err
	}
	if p.program != nil {
		if err := r.put(ctx, cibox.TrialProgram, p.program, 0o755); err != nil {
			return err
		}
	}
	if err := r.markServing(ctx); err != nil {
		return err
	}
	if err := r.putHostFile(ctx); err != nil {
		return err
	}
	if err := r.setUp(ctx, p, r.trial); err != nil { // a serving trial keeps a trial's pool limits; its mark gives it the rest
		return err
	}
	if err := r.putProofs(ctx, p); err != nil {
		return err
	}
	return r.putLiveFiles(ctx, p, there)
}

// putKeys puts each repository's deploy key at its place, and the pinned host key.
func (r *run) putKeys(ctx context.Context, p plan) error {
	box := r.d.Box
	for i, k := range box.RepoKeys() {
		if err := r.put(ctx, k.Key, []byte(p.deployKeys[i]), 0o600); err != nil {
			return err
		}
	}
	return r.put(ctx, box.KnownHosts(), []byte(box.Droplet.HostKey+"\n"), 0o644)
}

// putProofs says on the box which deploy keys this start put there.
func (r *run) putProofs(ctx context.Context, p plan) error {
	for i, k := range r.d.Box.RepoKeys() {
		sum := sha256.Sum256([]byte(p.deployKeys[i]))
		if err := r.put(ctx, k.Proof, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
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

// secrets is the secrets file's text: see cibox.Box.SecretPairs.
func (r *run) secrets(names []string, live bool) (string, error) {
	return envfile.Dump(r.d.Box.SecretPairs(r.d.Values.Get, names, live))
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
		text, err := envfile.Dump(box.SecretPairs(r.d.Values.Get, box.Names.Box, false))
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
	for _, k := range box.CaretakerKeys() {
		if err := r.putOptionalKey(ctx, k.Setting, k.OnBox, "the map caretaker will not run", false); err != nil {
			return err
		}
	}
	if box.Pages != nil {
		if err := r.putOptionalKey(ctx, box.Pages.KeyFileSecret, box.Pages.Key(), "the pages will not run", true); err != nil {
			return err
		}
	}
	if err := r.setUpUnderService(ctx); err != nil { // the files just put there become the daemon user's first
		return err
	}
	if _, err := r.run(ctx, "start the daemon", "systemctl start "+box.Services.Daemon, nil, scriptLimit); err != nil {
		r.showUnits(ctx, []string{box.Services.Daemon})
		return err
	}
	return nil
}

// setUpUnderService runs the set-up again under its service and, when it fails, says the end of that service's journal.
func (r *run) setUpUnderService(ctx context.Context) error {
	if _, err := r.run(ctx, "the set-up under its service", restartProvision(r.d.Box), nil, provisionLimit); err != nil {
		r.showProvisionJournal(ctx)
		return err
	}
	return nil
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
	if err := r.put(ctx, onBox, []byte(cibox.LF(string(data))), 0o600); err != nil {
		if soft {
			r.say("the pages key could not be sent (%v): the pages stay off", err)
			return nil
		}
		return err
	}
	return nil
}
