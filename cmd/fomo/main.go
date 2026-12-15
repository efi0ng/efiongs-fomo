// fomo is the Factory's launcher: `fomo <tool> [args...]` runs the tool the project's pin names, downloading its
// binary on first use and checking its sha256 on every use. See README.md.
//
//	fomo <tool> [args...]
//	fomo pin [--manifest FILE] latest|<tag>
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
	"github.com/efi0ng/efiongs-fomo/internal/startproc"
)

const usage = `usage: fomo <tool> [args...]
       fomo pin [--manifest FILE] latest|<tag>
       fomo --version`

// Exit statuses: 0 done, 2 a refusal (no binary for this machine, a bad sha256, a failed download, no pin, a wrong
// command line). A tool's own status is the status once it runs.
const (
	exitDone    = 0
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
	// start replaces this process with the tool (Mac, Linux: it returns only when that failed) or runs it as a child (Windows).
	start func(program string, args, environ []string) (int, error)
}

func systemEnv() env {
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return env{exe: exe, getenv: os.Getenv, goos: runtime.GOOS, goarch: runtime.GOARCH, home: os.UserHomeDir, src: launcher.Default(), start: startproc.Start}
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
		return pin(args[1:], out, e)
	}
	return runTool(args[0], args[1:], errs, e)
}

// pin is `fomo pin [--manifest FILE] latest|<tag>`: it rewrites the pin from a release's manifest.json and prints what moved.
func pin(args []string, out io.Writer, e env) (int, error) {
	flags := flag.NewFlagSet("pin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("manifest", launcher.PinPath(e.exe), "the pin to rewrite (default: the one beside this program)")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		return 0, launcher.Refusal{Msg: usage}
	}
	lines, err := e.src.Pin(*path, flags.Arg(0))
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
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
			return 0, launcher.Refusal{Msg: fmt.Sprintf("fomo: no pin beside %s, so %s is not run: run `fomo %s install` (or the package's first-download line) first", e.exe, tool, bootstrapTool)}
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
