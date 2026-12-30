// Package commands runs what the buttons ask, with no Python: the Factory's own commands through a folder's launcher (`ci-box` in the box
// file's folder, `dev-pod` in a project's checkout), and three commands of the Monitor's own program (a hidden wrapper that keeps the log and the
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
	// BoxSystem is set for the Droplet's buttons, which run from the box file's folder: the system whose naming rules decide which
	// inherited names are removed from the environment (BoxEnviron).
	BoxSystem string
}

// Environ is the environment the command starts with: for the Droplet's buttons the Monitor's own without the identity and the file
// pointers, else the Monitor's own with the project's identity, and nil when it has none.
func (c Command) Environ() []string {
	if c.BoxSystem != "" {
		return BoxEnviron(os.Environ(), c.BoxSystem)
	}
	return secretfile.WithIdentity(os.Environ(), c.Identity)
}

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
	// on a failure (about 300). With a box file the start goes on to refresh the product boxes that are up, and ci-box gives the central Droplet
	// and all of them one limit of 170 minutes, then 5 to destroy the Droplet it was building: 175 of the 180.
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
	// update: the package placed in each project and in the box file's folder (20 minutes each at most), the dev pod settings, the download and a minute for the new window.
	"update": 3 * time.Hour,
	// dev-pod drop (both kinds): the Factory tool's own look and removal waits, then Herdr's machine is forgotten: 40 minutes.
	"drop": 40 * time.Minute, "drop_force": 40 * time.Minute,
}

// Limit is how long the button's command may run; a product box's has the Droplet's.
func Limit(id string) (time.Duration, error) {
	kind, _, _ := strings.Cut(id, ":")
	key := id
	if _, ok := productBoxOf(id); ok {
		key = kind + ":droplet"
	}
	for _, key := range []string{key, kind} {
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
	Exe       string            // the Monitor's own program (os.Executable)
	State     string            // the Monitor's state folder, which the update works in
	Window    int               // the window's process id, which an update swaps for the new program
	Settings  string            // the settings file it was started with
	Logs      string            // the command logs folder
	Checkouts map[string]string // each listed project's checkout, by the project's name
	Names     sources.PodNames  // whose a pod is, by the beginning of its name
	// BoxFile is the box file the window was built from: the Droplet's buttons run from its folder and name it to ci-box, so a
	// ci-box.toml changed meanwhile does not move them to another Droplet. "" when the box file is not the Droplet's.
	BoxFile string
	// ProductBoxes are that box file's product boxes, by name: a button of one that is not among them runs nothing.
	ProductBoxes []string
	// DropProject is the project whose checkout a pod's Drop runs from, since `dev-pod drop` needs a project's dev pod settings.
	DropProject string
	Identities  map[string]string // each listed project's identity, by the project's name; a project with none is not in it
	GOOS        string            // the system's name, for the launcher's file name
	// NeedLauncher is whether a project's button is offered only where its checkout holds the launcher (the Mac); on Windows a missing
	// launcher shows when the command fails, in its log. The Droplet's buttons need it on every system; a removal is no project's.
	NeedLauncher bool
	Exists       func(path string) bool
}

// launcherIn is the Factory's launcher in a folder, placed by `fomo-agents install`.
func (r Resolver) launcherIn(folder string) string {
	return filepath.Join(folder, launcher.BinDir, launcher.Name(r.GOOS))
}

// BoxLauncher is the launcher the Droplet's buttons run, and whether it is there; "" when the box file is not the Droplet's.
func (r Resolver) BoxLauncher() (path string, there bool) {
	if r.BoxFile == "" {
		return "", false
	}
	path = r.launcherIn(filepath.Dir(r.BoxFile))
	return path, r.Exists(path)
}

// place is where a button's command runs: the folder, the identity it starts with, and whether it is one of the box file's
// buttons (the Droplet's and the product boxes').
type place struct {
	folder, identity string
	boxFile          bool
}

// productBoxOf is the product box a button is about: a Start, a Stop or a forced Stop of one.
func productBoxOf(id string) (name string, ok bool) {
	kind, rest, _ := strings.Cut(id, ":")
	name, box := strings.CutPrefix(rest, words.ProductBoxPrefix)
	return name, box && (kind == "start" || kind == "stop" || kind == "stop_now")
}

// place is the box file's folder for the Droplet's and the product boxes' buttons, and the checkout of the Drop's project for a drop of one of the central
// pool's pods. A removal belongs to none (see Runs).
func (r Resolver) place(id string) (place, error) {
	kind, rest, _ := strings.Cut(id, ":")
	box, isBox := productBoxOf(id)
	switch {
	case isBox && !slices.Contains(r.ProductBoxes, box):
		return place{}, fmt.Errorf("%q is not a product box of the box file", box)
	case isBox || rest == "droplet" && (kind == "start" || kind == "stop_start" || stopFlags[kind] != nil):
		if r.BoxFile == "" {
			return place{}, fmt.Errorf("the Droplet's buttons need the box file that names it")
		}
		return place{folder: filepath.Dir(r.BoxFile), boxFile: true}, nil
	case (kind == "drop" || kind == "drop_force") && words.ValidPodName(rest):
		if _, ours := r.Names.Of(rest); !ours {
			return place{}, fmt.Errorf("%q is not a pod of the Factory's", rest)
		}
		if r.DropProject == "" {
			return place{}, fmt.Errorf("a pod's Drop needs the box file that names the Droplet and a listed project")
		}
		return place{folder: r.Checkouts[r.DropProject], identity: r.Identities[r.DropProject]}, nil
	}
	return place{}, fmt.Errorf("%q runs no command", id)
}

// Command is the command line of a button, from the folder it belongs to. A button that runs no command of ours is an error.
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
	at, err := r.place(id)
	if err != nil {
		return Command{}, err
	}
	launch := r.launcherIn(at.folder)
	c := Command{Dir: at.folder, Limit: limit, Identity: at.identity}
	if at.boxFile {
		c.BoxSystem = r.GOOS
	}
	var product []string
	if name, ok := productBoxOf(id); ok {
		product = []string{"--product", name}
	}
	switch {
	case kind == "start":
		c.Program, c.Args = launch, append([]string{"ci-box", "start", "--box", r.BoxFile}, product...)
	case kind == "stop_start":
		c.Program, c.Args = r.Exe, []string{StopStartCommand, "--logs", r.Logs, "--launcher", launch, "--box", r.BoxFile}
	case stopFlags[kind] != nil:
		c.Program, c.Args = launch, append(append([]string{"ci-box", "stop", "--box", r.BoxFile}, product...), stopFlags[kind]...)
	case kind == "drop": // --json so its refusal is read; --force only for the button offered behind the second question
		c.Program, c.Args = launch, []string{"dev-pod", "drop", "--json", rest}
	case kind == "drop_force":
		c.Program, c.Args = launch, []string{"dev-pod", "drop", "--json", "--force", rest}
	}
	return c, nil
}

// Runs is whether this computer can run the button: its command resolves and, where a launcher is needed, its folder holds it. The
// Droplet's buttons need it on every system. A removal needs no launcher: the Monitor's own program asks the providers.
func (r Resolver) Runs(id string) bool {
	if _, err := r.Command(id); err != nil {
		return false
	}
	if kind, _, _ := strings.Cut(id, ":"); kind == "remove" {
		return true
	}
	at, err := r.place(id)
	if !r.NeedLauncher && !at.boxFile {
		return true
	}
	return err == nil && r.Exists(r.launcherIn(at.folder))
}

// CheckSettingsArgs is the command line of CheckSettingsCommand for a settings file: the one `monitor` accepts, whatever release runs it.
func CheckSettingsArgs(file string) []string {
	return []string{CheckSettingsCommand, "--settings", file}
}
