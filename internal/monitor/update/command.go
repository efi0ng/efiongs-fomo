package update

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// The modes of the hidden `update` command.
const (
	ModeAuto    = "auto"    // the unattended update
	ModeInstall = "install" // the Install button: the newest release, though it was held back
	ModeBack    = "back"    // the Go back button
)

// toolLimit is how long one of the Factory's commands may take in an update.
const toolLimit = 20 * time.Minute

// Tables says whether a project's factory.toml has an [agents] table; the rest of the file is other tools' and is not read.
func Tables(checkout string) (agents bool, err error) {
	var f struct {
		Agents map[string]any `toml:"agents"`
	}
	if _, err := toml.DecodeFile(filepath.Join(checkout, "factory.toml"), &f); err != nil {
		return false, err
	}
	return f.Agents != nil, nil
}

// Projects are the listed projects as the update needs them. A project whose factory.toml cannot be read is left out and named in the
// error, which comes with the projects that were read.
func Projects(s settings.Settings) ([]Project, error) {
	var out []Project
	var skipped []error
	for _, p := range s.Projects {
		agents, err := Tables(p.Checkout)
		if err != nil {
			skipped = append(skipped, fmt.Errorf("project %s is skipped: %w", p.Name, err))
			continue
		}
		out = append(out, Project{Name: p.Name, Checkout: p.Checkout, Identity: p.Identity, Agents: agents})
	}
	return out, errors.Join(skipped...)
}

// loadProjects reads monitor.toml and each project's factory.toml. A monitor.toml this Monitor refuses, or a project whose factory.toml cannot
// be read, does not stop the update: it runs with the projects that could be read, and the failure is named.
func loadProjects(file string, env settings.Env) ([]Project, []error) {
	s, err := settings.Load(file, env)
	if err != nil {
		return nil, []error{err}
	}
	projects, err := Projects(s)
	if err != nil {
		return projects, []error{err}
	}
	return projects, nil
}

// Run is the hidden `update` command: args are what the button's command line gives (--settings FILE --state DIR --window PID --mode MODE),
// its output is the command's log. It returns the exit code: 0 done, 1 stopped with a reason (said on out), 2 a wrong command line. suite
// is the release of this program.
func Run(args []string, out io.Writer, env settings.Env, suite string) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(out)
	file, state, mode := flags.String("settings", "", ""), flags.String("state", "", ""), flags.String("mode", ModeAuto, "")
	window := flags.Int("window", 0, "")
	if flags.Parse(args) != nil || *file == "" || *state == "" || flags.NArg() > 0 {
		return 2
	}
	say := func(line string) { fmt.Fprintln(out, line) }
	fail := func(err error) int { say("Not updated: " + err.Error()); return 1 }
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	cache, cacheErr := launcher.CacheRoot(os.Getenv, runtime.GOOS, os.UserHomeDir)
	if !ok || cacheErr != nil {
		// Nothing can be downloaded, but the run still ends in the state, so the Last update row says why (and a refused monitor.toml too).
		failed := []error{fmt.Errorf("this computer has no place for the Factory's programs")}
		if _, serr := settings.Load(*file, env); serr != nil {
			failed = append(failed, serr)
		}
		err := joinFailures(failed)
		Update{State: *state, Say: say}.finish(err)
		return fail(err)
	}
	store := Store{Dir: *state, GOOS: runtime.GOOS}
	installer := Installer{Store: store, Entry: SystemEntry()}
	u := Update{
		Load: func() ([]Project, []error) { return loadProjects(*file, env) }, Tool: realTool(out),
		Source: launcher.Default(), Cache: cache, Key: key, Store: store, State: *state, Running: suite, Exe: exe, Say: say,
		Check: SettingsCheck{File: *file}.Run,
		Swap: Swap{State: *state, Window: *window, OldExe: exe, Start: func(program string) (int, error) { return commands.Start(program, "--settings", *file) },
			End:   func(pid int) bool { return commands.End(pid, sources.PidAlive) },
			Alive: sources.PidAlive, Now: time.Now, Sleep: time.Sleep}.To,
		Repoint: installer.Repoint,
	}
	boxFile, err := cibox.BoxFilePath("")
	if err != nil {
		u.Earlier = append(u.Earlier, fmt.Errorf("the dev pod settings were not written: %w", err))
	}
	if boxFile != "" {
		u.BoxFolder = filepath.Dir(boxFile)
	}
	switch *mode {
	case ModeAuto:
		err = u.Auto()
	case ModeInstall:
		err = u.Install()
	case ModeBack:
		err = u.Back()
	default:
		return 2
	}
	if err != nil {
		return fail(err)
	}
	say("Done")
	return 0
}

// realTool runs the Factory's tool through the project's own launcher in its checkout, its output in the log.
func realTool(out io.Writer) func(Project, ...string) error {
	return func(p Project, args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), toolLimit)
		defer cancel()
		cmd := toolCommand(ctx, out, p, args)
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("it took longer than %d minutes", int(toolLimit.Minutes()))
			}
			return err
		}
		return nil
	}
}

// toolCommand is one tool run: the folder's launcher, in that folder. A project's runs with its identity in this command's environment only,
// the box file's folder's without any inherited identity or file pointers.
func toolCommand(ctx context.Context, out io.Writer, p Project, args []string) *exec.Cmd {
	cmd := command.Context(ctx, filepath.Join(p.Checkout, launcher.BinDir, launcher.Name(runtime.GOOS)), args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = p.Checkout, out, out
	if p.Box {
		cmd.Env = commands.BoxEnviron(os.Environ(), runtime.GOOS)
	} else {
		cmd.Env = secretfile.WithIdentity(os.Environ(), p.Identity)
	}
	return cmd
}
