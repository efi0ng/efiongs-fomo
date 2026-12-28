// Command monitor is the Factory's Monitor: one program for every product line, set up from one settings file on the computer. With no
// command it shows the window (Windows, and a Mac build with a window); `check` reads the settings and says what the Monitor would read.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/check"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/launch"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/update"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/window"
)

const (
	exitMistake = 1
	exitUsage   = 2
)

const help = `usage: monitor [--settings FILE]
       monitor check [--settings FILE]
       monitor install
       monitor --version
       monitor --help

monitor   shows the window: Windows and the Mac have one, Linux has none (the program says so and exits 2).
check     prints each project in the settings file and what the Monitor would read for it, names every mistake and writes
          nothing. A secret's value is never printed.
install   puts this program in the Monitor's own folder under its release, makes its way in (the Start menu on Windows, the Applications
          folder on a Mac) and starts it. Run again, it changes nothing. Only a released build installs.
--settings FILE   the settings file; default is monitor/monitor.toml in efiongs-fomo's folder of the user's settings folder.
The window's Start and Stop of the Droplet run from the folder of the box file this computer's ci-box.toml names, with the launcher
there, and are shown only where it is there. A pod's Drop runs from the first listed project's checkout.

exit: 0 no mistake; 1 a mistake (named on stderr); 2 a wrong command line, or a system with no window.
`

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install`
// binary, "(devel)" under `go run`, a pseudo-version for `go build` in a checkout, and "(devel)" when there is none.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("monitor v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

func main() {
	if len(os.Args) > 1 && !commands.IsHidden(os.Args[1]) && os.Args[1] != commands.UpdateCommand {
		window.JoinConsole() // built for the window, it has no console of its own: what it prints goes to the terminal that ran it
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, settings.HostEnv(), showWindow))
}

func buildSuite() string { info, ok := debug.ReadBuildInfo(); return suiteVersion(info, ok) }

// updateRun and install are the commands that change the computer; a test gives others.
var (
	updateRun = func(args []string, out io.Writer, env settings.Env) int {
		return update.Run(args, out, env, buildSuite())
	}
	install = realInstall
)

func realInstall(out io.Writer) int {
	if !windowAvailable() {
		fmt.Fprintln(out, "monitor: this system has no window for the Monitor, so there is nothing to install")
		return exitUsage
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(out, "monitor:", err)
		return exitMistake
	}
	store := update.Store{Dir: launch.StateDir(), GOOS: runtime.GOOS}
	line, err := update.Installer{Store: store, Entry: update.SystemEntry(), Exe: exe, Tag: buildSuite(),
		Start: func(program string) error { _, err := commands.Start(program); return err }}.Install()
	if err != nil {
		fmt.Fprintln(out, "monitor:", err)
		return exitMistake
	}
	fmt.Fprintln(out, line)
	return 0
}

// showWindow is the window of this system; a test gives another.
func showWindow(path string, env settings.Env) int {
	return launch.Window(launch.Config{SettingsPath: path, Env: env, Version: "v" + Version, Suite: buildSuite()})
}

func run(args []string, out, errs io.Writer, env settings.Env, window func(path string, env settings.Env) int) int {
	if len(args) > 0 && args[0] == commands.UpdateCommand { // the update, run apart from the window by a button or by the unattended update
		return updateRun(args[1:], out, env)
	}
	if len(args) > 0 && commands.IsHidden(args[0]) { // a button's command line, run by the Monitor's own program apart from the window
		return commands.Hidden(args, out, env)
	}
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "--help", "-h", "help":
			fmt.Fprint(out, help)
			return 0
		}
	}
	command := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	if command != "" && command != "check" && command != "install" {
		fmt.Fprint(errs, help)
		return exitUsage
	}
	flags := flag.NewFlagSet("monitor "+command, flag.ContinueOnError)
	flags.SetOutput(errs)
	file := flags.String("settings", "", "the settings file")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return exitUsage
	}
	if command == "install" {
		if len(args) > 0 {
			fmt.Fprint(errs, help)
			return exitUsage
		}
		return install(out)
	}
	if command == "" && !windowAvailable() {
		fmt.Fprintln(errs, "monitor: this system has no window for the Monitor (Windows and the Mac have one); `monitor check` works here")
		return exitUsage
	}
	path := *file
	if path == "" {
		var err error
		if path, err = settings.DefaultPath(); err != nil {
			fmt.Fprintln(errs, "monitor:", err)
			return exitUsage
		}
	}
	if command == "" {
		// The commands the window starts run in the logs folder, so a relative path would name another file there.
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return window(path, env)
	}
	if check.Run(out, errs, path, env) > 0 {
		return exitMistake
	}
	return 0
}

// windowAvailable is whether this build can show a window; a test on a system that has one still reaches the Linux answer through this.
var windowAvailable = func() bool { return window.Available }
