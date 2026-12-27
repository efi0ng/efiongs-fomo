// Package commands runs what the buttons ask, with no Python: the Factory's own commands (`ci-box`, `dev-pod`) through the launcher of the
// checkout of the project they belong to, and three commands of the Monitor's own program (a hidden wrapper that keeps the log and the
// time limit, Stop while the Droplet starts, and the removal of a machine). Each runs apart from the window, one at a time, with a log the
// next window reads. The page only names a button; it runs only if the latest readings offer it, so a command the page invents, or one the
// state no longer allows, never runs.
package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Hidden commands of the Monitor's own program. They are not in its usage: only a button's wrapped command line names them.
const (
	DetachedCommand  = "detached"
	StopStartCommand = "stop-start"
	RemoveCommand    = "remove"
	// UpdateCommand is the Monitor's update; it is run by `monitor`'s main, not by Hidden (it needs the program's own release).
	UpdateCommand = "update"
	// CheckSettingsCommand loads a settings file and nothing else: exit 0 passes, anything else prints the reason and exits non-zero. It has no
	// window, so it runs on every system. CONTRACT: the update runs it from the downloaded release on the running Monitor's settings file,
	// and every later release keeps its name, its arguments (CheckSettingsArgs) and its pass (exit 0); a release that changes any of them
	// is held back by the releases before it.
	CheckSettingsCommand = "check-settings"
)

// Command is what one button runs: a program with its arguments, from a folder, with the longest it may take.
type Command struct {
	Program string
	Args    []string
	Dir     string
	Limit   time.Duration
	// Identity is the FOMO_IDENTITY of the project the command belongs to, "" for none (and for the Monitor's own commands).
	Identity string
}

// Environ is the environment the command starts with: the Monitor's own, with the project's identity; nil when it has none.
func (c Command) Environ() []string { return secretfile.WithIdentity(os.Environ(), c.Identity) }

// Wrapped is the command line that runs c apart from the window: the Monitor's own program as the hidden wrapper, which writes the pid and
// the exit code to the log and, after the limit, ends the command and everything it started. A command line never carries a secret.
func (c Command) Wrapped(exe string) (program string, args []string) {
	args = []string{DetachedCommand, "--timeout", strconv.Itoa(int(c.Limit.Seconds())), "--", c.Program}
	return exe, append(args, c.Args...)
}

// limits is how long each button's command may run: its own longest wait plus a margin, so a limit never ends a command before its own
// wait would. Past it the wrapper ends the command and what it started, and the log says so. Keys are the button's id, else its kind.
var limits = map[string]time.Duration{
	// ci-box start, worst case 7,860 s: region probes (about 300), the Droplet active 5 min, Tailscale join 8 min, SSH 3 min (+60 s of a
	// last probe), install ssh timeouts 1200 + 1500 + 1500, pool install 300 + 1500 + 60, the pool answering 3 min, and destroying the box
	// on a failure (about 300). With a box file the start goes on to the product boxes, and ci-box gives the central Droplet and all of them one
	// limit of 170 minutes, then 5 to destroy the box it was building: 175 of the 180.
	"start:droplet": 3 * time.Hour,
	// ci-box stop --wait: the landing wait is --wait-minutes (default 60) = 3,600 s, then the pool sweep (180), the tailnet logout and the
	// Droplet's destruction (about 600 together). 90 minutes.
	"stop:droplet":       90 * time.Minute,
	"stop_after:droplet": 90 * time.Minute,
	// ci-box stop --force and stop-start (ends the start's tree, then ci-box stop --force): no landing wait; the same end, about 600 s.
	"stop_now:droplet":   20 * time.Minute,
	"stop_start:droplet": 20 * time.Minute,
	// remove: a few provider REST calls, each with a 60 s timeout.
	"remove": 10 * time.Minute,
	// update: the package placed in each project (20 minutes each at most), the dev pod settings, the download and a minute for the new window.
	"update": 3 * time.Hour,
	// dev-pod drop (both kinds): the Factory tool's own look and removal waits, then Herdr's machine is forgotten: 40 minutes.
	"drop": 40 * time.Minute, "drop_force": 40 * time.Minute,
}

// Limit is how long the button's command may run.
func Limit(id string) (time.Duration, error) {
	kind, _, _ := strings.Cut(id, ":")
	for _, key := range []string{id, kind} {
		if d, ok := limits[key]; ok {
			return d, nil
		}
	}
	return 0, fmt.Errorf("%q has no time limit", id)
}

// stopFlags are what each kind of stop adds to `ci-box stop`: a plain Stop waits for the Droplet's stop to finish, Stop now forces.
var stopFlags = map[string][]string{"stop": {"--wait"}, "stop_after": {"--wait"}, "stop_now": {"--force"}}

// machineID is the shape of a provider's machine id: it goes on a command line.
var machineID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Resolver turns a button's id into its command. The Monitor's own program and its settings file are what the hidden commands are given.
type Resolver struct {
	Exe        string            // the Monitor's own program (os.Executable)
	State      string            // the Monitor's state folder, which the update works in
	Window     int               // the window's process id, which an update swaps for the new program
	Settings   string            // the settings file it was started with
	Logs       string            // the command logs folder
	Checkouts  map[string]string // each listed project's checkout, by the project's name
	Names      sources.PodNames  // whose a pod is, by the beginning of its name
	BoxProject string            // the project whose checkout the Droplet's buttons run from
	Identities map[string]string // each listed project's identity, by the project's name; a project with none is not in it
	GOOS       string            // the system's name, for the launcher's file name
	// NeedLauncher is whether a button is offered only where its project's checkout holds the launcher (the Mac); on Windows a missing
	// launcher shows when the command fails, in its log.
	NeedLauncher bool
	Exists       func(path string) bool
}

// Launcher is the Factory's launcher in a project's checkout, placed by `fomo-agents install`.
func (r Resolver) Launcher(project string) (string, bool) {
	checkout, ok := r.Checkouts[project]
	if !ok {
		return "", false
	}
	return filepath.Join(checkout, launcher.BinDir, launcher.Name(r.GOOS)), true
}

// owner is the project a button belongs to: the box's for the Droplet's buttons and for a drop of one of its pool's pods. A removal belongs to none (see Runs).
func (r Resolver) owner(id string) (project string, err error) {
	kind, rest, _ := strings.Cut(id, ":")
	switch {
	case rest == "droplet" && (kind == "start" || kind == "stop_start" || stopFlags[kind] != nil):
		if r.BoxProject == "" {
			return "", fmt.Errorf("the Droplet's buttons need the box file that names it and a listed project")
		}
		return r.BoxProject, nil
	case (kind == "drop" || kind == "drop_force") && words.ValidPodName(rest):
		if _, ours := r.Names.Of(rest); ours { // the central pool's: dropped as the Droplet's buttons run, from the box project's checkout
			if r.BoxProject == "" {
				return "", fmt.Errorf("a pod's Drop needs the box file that names the Droplet and a listed project")
			}
			return r.BoxProject, nil
		}
		return "", fmt.Errorf("%q is not a pod of the Factory's", rest)
	}
	return "", fmt.Errorf("%q runs no command", id)
}

// Command is the command line of a button, from the project's checkout. A button that runs no command of ours is an error.
func (r Resolver) Command(id string) (Command, error) {
	limit, err := Limit(id)
	if err != nil {
		return Command{}, err
	}
	kind, rest, _ := strings.Cut(id, ":")
	if kind == "remove" {
		provider, machine, ok := strings.Cut(rest, ":")
		if !ok || !slices.Contains(sources.Providers, provider) || !machineID.MatchString(machine) {
			return Command{}, fmt.Errorf("%q runs no command", id)
		}
		return Command{Program: r.Exe, Args: []string{RemoveCommand, "--settings", r.Settings, provider, machine}, Dir: r.Logs, Limit: limit}, nil
	}
	if kind == "update" {
		if rest != "auto" && rest != "install" && rest != "back" {
			return Command{}, fmt.Errorf("%q runs no command", id)
		}
		return Command{Program: r.Exe, Dir: r.Logs, Limit: limit, Args: []string{UpdateCommand, "--settings", r.Settings, "--state", r.State,
			"--window", strconv.Itoa(r.Window), "--mode", rest}}, nil
	}
	project, err := r.owner(id)
	if err != nil {
		return Command{}, err
	}
	launch, _ := r.Launcher(project)
	c := Command{Dir: r.Checkouts[project], Limit: limit, Identity: r.Identities[project]}
	switch {
	case id == "start:droplet":
		c.Program, c.Args = launch, []string{"ci-box", "start"}
	case kind == "stop_start":
		c.Program, c.Args = r.Exe, []string{StopStartCommand, "--logs", r.Logs, "--launcher", launch}
	case stopFlags[kind] != nil:
		c.Program, c.Args = launch, append([]string{"ci-box", "stop"}, stopFlags[kind]...)
	case kind == "drop": // --json so its refusal is read; --force only for the button offered behind the second question
		c.Program, c.Args = launch, []string{"dev-pod", "drop", "--json", rest}
	case kind == "drop_force":
		c.Program, c.Args = launch, []string{"dev-pod", "drop", "--json", "--force", rest}
	}
	return c, nil
}

// Runs is whether this computer can run the button: its command resolves and, where a launcher is needed, the project's checkout holds it.
// A removal needs no checkout of its own (it asks the providers), so it is offered where any listed project has its launcher.
func (r Resolver) Runs(id string) bool {
	if _, err := r.Command(id); err != nil {
		return false
	}
	if !r.NeedLauncher {
		return true
	}
	if kind, _, _ := strings.Cut(id, ":"); kind == "remove" {
		for project := range r.Checkouts {
			if launch, _ := r.Launcher(project); r.Exists(launch) {
				return true
			}
		}
		return false
	}
	project, _ := r.owner(id)
	launch, _ := r.Launcher(project)
	return r.Exists(launch)
}

// CheckSettingsArgs is the command line of CheckSettingsCommand for a settings file: the one `monitor` accepts, whatever release runs it.
func CheckSettingsArgs(file string) []string {
	return []string{CheckSettingsCommand, "--settings", file}
}
