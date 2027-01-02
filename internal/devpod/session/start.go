package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

// Starter starts the session on a pod `up` has set up. Its Start is devpod.Deps.Start.
type Starter struct {
	Config  config.Config
	Task    Task
	Harness string
	KeyFile string // the caller's private key, for the ssh line Herdr and the attach line use
	Dial    func(devpod.Role, devpod.Access) devpod.Pod
	Local   Local
	Windows bool // the caller's machine is Windows: Herdr's command line is quoted its way
	Sleep   func(time.Duration)
	Say     func(string)
}

// Start puts the first prompt (and the launcher, unless the project has its own) on the pod and starts the session: in Herdr
// where `hc` is on the caller's path, else in tmux over ssh. Nothing the owner wrote is in a command line: the prompt is a
// command's input.
func (s Starter) Start(ctx context.Context, up devpod.Up) error {
	sess := s.Config.Session
	acc := devpod.Access{Address: up.Address, Port: up.Port, HostKey: up.HostKey}
	work := s.Dial(devpod.AsWork, acc)
	launcher, file := LauncherPath, `"$HOME/.fomo/`+PromptName+`"`
	clone := ""
	if sess.Command != "" { // the project's own launcher: started as it was, in the first repository
		launcher, clone = sess.Command, s.Config.Repos[0]
		if sess.PromptFile != "" {
			file = podssh.Quote(sess.PromptFile)
		}
	} else {
		var err error
		if clone, err = s.clone(ctx, work); err != nil {
			return err
		}
		if err = s.placeLauncher(ctx, acc, clone); err != nil {
			return err
		}
	}
	if err := s.exec(ctx, work, "umask 077; mkdir -p \"$(dirname "+file+")\" && cat > "+file, []byte(s.Task.Prompt(sess.Note))); err != nil {
		return fmt.Errorf("the first prompt could not be put on the pod (%v)", err)
	}
	ssh := s.ssh(up)
	words, err := "", error(nil)
	if s.Local.Has("hc") {
		words, err = s.herdr(ctx, MachineName(up.Name), ssh, clone, launcher)
	} else {
		words, err = s.tmux(ctx, work, ssh, clone, launcher)
	}
	if err != nil {
		return err
	}
	s.Say(words)
	return nil
}

// exec runs a command on the pod as the work user and says what it printed when it fails.
func (s Starter) exec(ctx context.Context, pod devpod.Pod, command string, stdin []byte) error {
	var out bytes.Buffer
	rc, err := pod.Exec(ctx, command, stdin, &out)
	switch {
	case err != nil:
		return err
	case rc != 0:
		return fmt.Errorf("exit %d: %s", rc, strings.TrimSpace(out.String()))
	}
	return nil
}

// clone is the repository of repos whose factory.toml names the project's file ([dev_pod] config; any when the file was
// given with --config): the launcher starts in it and reads the product's hooks from it.
func (s Starter) clone(ctx context.Context, work devpod.Pod) (string, error) {
	for _, repo := range s.Config.Repos {
		file := path.Join(repo, "factory.toml")
		var out bytes.Buffer
		rc, err := work.Exec(ctx, "[ ! -f "+podssh.Quote(file)+" ] || cat "+podssh.Quote(file), nil, &out)
		if err != nil || rc != 0 {
			return "", fmt.Errorf("%s could not be read on the pod", file)
		}
		var f struct {
			DevPod *struct{ Config string } `toml:"dev_pod"`
		}
		if _, err := toml.Decode(out.String(), &f); err != nil || f.DevPod == nil || f.DevPod.Config == "" {
			continue
		}
		if s.Config.ProjectConfig == "" || f.DevPod.Config == s.Config.ProjectConfig {
			return repo, nil
		}
	}
	return "", errors.New("no clone in repos has a factory.toml whose [dev_pod] config names the project's file, so the launcher has no clone to start in")
}

// placeLauncher puts the launcher on the pod as root, for the clone and the project's model file.
func (s Starter) placeLauncher(ctx context.Context, acc devpod.Access, clone string) error {
	pod := s.Dial(devpod.AsRoot, acc)
	script := LauncherScript(LauncherSettings{Clone: clone, ModelFile: s.Config.Session.ModelFile, ToolsDir: ToolsDir, Place: PlacePod})
	if err := pod.Upload(ctx, LauncherPath, []byte(script)); err != nil {
		return fmt.Errorf("the launcher could not be put on the pod (%v)", err)
	}
	if err := s.exec(ctx, pod, "chmod 755 "+podssh.Quote(LauncherPath), nil); err != nil {
		return fmt.Errorf("the launcher could not be made runnable (%v)", err)
	}
	return nil
}

// ssh is the login as the work user that Herdr's machine and the attach line use: the caller's key only, nothing asked, and
// the host key held to the file `up` pinned it in (without one, the first key seen is taken, silently).
func (s Starter) ssh(up devpod.Up) []string {
	check := []string{"-o", "StrictHostKeyChecking=accept-new"}
	if up.KnownHosts != "" {
		check = []string{"-o", "StrictHostKeyChecking=yes", "-o", sshopt.KnownHosts(strings.ReplaceAll(up.KnownHosts, `\`, "/"))}
	}
	argv := []string{"ssh", "-i", s.KeyFile, "-p", fmt.Sprint(up.Port), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes"}
	return append(append(argv, check...), up.User+"@"+up.Address)
}

// tmux starts the launcher in a detached session named for the task and checks that it stays up.
func (s Starter) tmux(ctx context.Context, work devpod.Pod, ssh []string, clone, launcher string) (string, error) {
	name := podssh.Quote(s.Task.Name())
	start := "tmux new-session -d -s " + name + " -c " + podssh.Quote(clone) + " " + podssh.Quote(launcher) + " " + podssh.Quote(s.Harness) + " && sleep 5 && tmux has-session -t " + name
	if err := s.exec(ctx, work, start, nil); err != nil {
		return "", fmt.Errorf("the tmux session did not start or did not stay up (%v)", err)
	}
	attach := append(append([]string{}, ssh...), "-t", "tmux", "attach", "-t", s.Task.Name())
	return "session in tmux on the pod; attach with: " + CommandLine(s.Windows, attach), nil
}

// Wanted is whether `up` starts a session: the project's file has a [session] table, and --no-session was not given.
func Wanted(c config.Config, noSession bool) bool { return c.Session != nil && !noSession }
