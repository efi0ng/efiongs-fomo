// fomo is the Factory's launcher: `fomo <tool> [args...]` runs the tool the project's pin names, downloading its
// binary on first use and checking its sha256 on every use. See README.md.
//
//	fomo <tool> [args...]
//	fomo pin [--manifest FILE] [--change-dir DIR] [--message FILE] latest|<tag>
//	fomo pin check --repo R --pr N --sha S
//	fomo pin release-bot
//	fomo --version
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/pin"
	"github.com/efi0ng/efiongs-fomo/internal/startproc"
)

const usage = `usage: fomo <tool> [args...]
       fomo pin [--manifest FILE] [--change-dir DIR] [--message FILE] latest|<tag>
       fomo pin check --repo R --pr N --sha S
       fomo pin release-bot
       fomo --version`

// Exit statuses: 0 done, 1 `pin check` found the pull request not pure, 2 a refusal (no binary for this machine, a bad sha256, a failed download, no pin, a wrong
// command line). A tool's own status is the status once it runs.
const (
	exitDone    = 0
	exitNotPure = 1 // `pin check`: not a pure pin
	exitRefused = 2
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, systemEnv())) }

// env is what the tool reads from the machine, so a test can give its own.
type env struct {
	exe          string // this program's file, which says where the pin is
	getenv       func(string) string
	goos, goarch string
	home         func() (string, error)
	src          launcher.Source
	api          string // GitHub's API, for `pin check`
	// start replaces this process with the tool (Mac, Linux: it returns only when that failed) or runs it as a child (Windows).
	start func(program string, args, environ []string) (int, error)
}

func systemEnv() env {
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return env{exe: exe, getenv: os.Getenv, goos: runtime.GOOS, goarch: runtime.GOARCH, home: os.UserHomeDir, src: launcher.Default(), api: pin.GitHubAPI, start: startproc.Start}
}

func run(args []string, out, errs io.Writer, e env) int {
	code, err := dispatch(args, out, errs, e)
	var refusal launcher.Refusal
	switch {
	case err == nil:
		return code
	case errors.As(err, &refusal):
		fmt.Fprintln(errs, refusal)
	default:
		fmt.Fprintf(errs, "fomo: %v\n", err)
	}
	return exitRefused
}

func dispatch(args []string, out, errs io.Writer, e env) (int, error) {
	if len(args) == 0 {
		return 0, launcher.Refusal{Msg: usage}
	}
	switch args[0] {
	case "--version":
		fmt.Fprintln(out, versionLine(e.exe))
		return exitDone, nil
	case "pin":
		return pinCommand(args[1:], out, errs, e)
	}
	return runTool(args[0], args[1:], errs, e)
}

// pinCommand is `fomo pin [--manifest FILE] [--change-dir DIR] [--message FILE] latest|<tag>`: it rewrites the pin from a
// release's manifest.json and prints what moved. The flags also write the pin's change file and commit message, the
// text `fomo pin check` accepts. `pin check` and `pin release-bot` are the pin pull request's judge (internal/pin).
func pinCommand(args []string, out, errs io.Writer, e env) (int, error) {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return pinCheck(args[1:], out, errs, e)
		case "release-bot":
			if len(args) != 1 {
				return 0, launcher.Refusal{Msg: usage}
			}
			fmt.Fprintln(out, pin.ReleaseBot)
			return exitDone, nil
		}
	}
	flags := flag.NewFlagSet("pin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("manifest", launcher.PinPath(e.exe), "the pin to rewrite (default: the one beside this program)")
	changeDir := flags.String("change-dir", "", "also write the pin's change file, pin-suite-<suite>.md, in this folder")
	message := flags.String("message", "", "also write the pin's commit message to this file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		return 0, launcher.Refusal{Msg: usage}
	}
	lines, next, err := e.src.Pin(*path, flags.Arg(0))
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
	if *changeDir != "" {
		if err := os.MkdirAll(*changeDir, 0o755); err != nil {
			return 0, err
		}
		file := filepath.Join(*changeDir, filepath.Base(pin.ChangeFilePath(next.Suite)))
		if err := os.WriteFile(file, []byte(pin.ChangeFileText(lines)), 0o644); err != nil {
			return 0, err
		}
	}
	if *message != "" {
		if err := os.WriteFile(*message, []byte(pin.CommitMessage(next.Suite, true)), 0o644); err != nil {
			return 0, err
		}
	}
	return exitDone, nil
}

// pinCheck is `fomo pin check --repo R --pr N --sha S`: exit 0 and "pincheck: pure pin" for a pure pin, else exit 1 and
// one "pincheck: not pure: <reason>" line, errors included. GITHUB_TOKEN, when set, goes with every request. The log
// (each failed try, and the requests made) goes to errs: the workflow takes out as the reason.
func pinCheck(args []string, out, errs io.Writer, e env) (int, error) {
	flags := flag.NewFlagSet("pin check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	repo := flags.String("repo", "", "the repository, owner/name")
	number := flags.Int("pr", 0, "the pull request's number")
	sha := flags.String("sha", "", "the head commit being checked")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *repo == "" || *number == 0 || *sha == "" {
		return 0, launcher.Refusal{Msg: usage}
	}
	checker := pin.NewChecker(e.getenv("GITHUB_TOKEN"))
	checker.API = e.api
	checker.Log = errs
	if why := checker.Check(*repo, *number, *sha); why != "" {
		fmt.Fprintf(out, "pincheck: not pure: %s\n", why)
		return exitNotPure, nil
	}
	fmt.Fprintln(out, "pincheck: pure pin")
	return exitDone, nil
}

// bootstrapTool is the only tool a program with no pin runs: it places the .fomo that holds the pin.
const bootstrapTool = "fomo-agents"

// runTool runs tool of the pinned suite with args, unchanged. The pin is the .fomo beside this program, never the
// current folder's; a program with none (the one just downloaded) takes the newest suite's for bootstrapTool only.
func runTool(tool string, args []string, errs io.Writer, e env) (int, error) {
	pin, err := launcher.LoadPin(launcher.PinPath(e.exe))
	if err != nil {
		if _, statErr := os.Stat(launcher.PinPath(e.exe)); !errors.Is(statErr, os.ErrNotExist) {
			return 0, err
		}
		if tool != bootstrapTool {
			return 0, launcher.Refusal{Msg: fmt.Sprintf("fomo: no pin beside %s, so %s is not run: run `fomo %s install` (or the newest efiongs-fomo release's first-download script) first", e.exe, tool, bootstrapTool)}
		}
		fmt.Fprintf(errs, "fomo: no pin beside %s; using the newest suite\n", e.exe)
		if pin, _, err = e.src.Manifest("latest"); err != nil {
			return 0, err
		}
	}
	key, ok := launcher.PlatformKey(e.goos, e.goarch)
	if !ok {
		return 0, launcher.Refusal{Msg: fmt.Sprintf("fomo: no tool binaries for %s %s", e.goos, e.goarch)}
	}
	cache, err := launcher.CacheRoot(e.getenv, e.goos, e.home)
	if err != nil {
		return 0, err
	}
	program, err := e.src.Ensure(pin, tool, cache, key)
	if err != nil {
		return 0, err
	}
	code, err := e.start(program, args, os.Environ())
	if err != nil {
		return 0, fmt.Errorf("cannot start %s: %v", program, err)
	}
	return code, nil
}

// suiteVersion is the suite this binary was built from: the module version the release build records.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

// versionLine ends, as every tool's does, with the suite it was built from (the release job checks it); the suite the
// pin beside it names, which it runs tools from, comes before.
func versionLine(exe string) string {
	info, ok := debug.ReadBuildInfo()
	line := "fomo v" + Version
	if pin, err := launcher.LoadPin(launcher.PinPath(exe)); err == nil {
		line += ", pinned suite " + pin.Suite
	}
	return line + " (efiongs-fomo " + suiteVersion(info, ok) + ")"
}
