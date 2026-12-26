package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/startproc"
)

// launchEnv is what `run` needs from the machine, so a test can give its own.
type launchEnv struct {
	lookPath func(name string) (string, error)
	// start runs program with args in this process's place (Unix: it returns only when that failed) or as a child it
	// waits for (Windows); a child's exit status is the code.
	start   func(program string, args, environ []string) (code int, err error)
	chdir   func(dir string) error // the Floor manager moves into its place before it starts (a harness has no folder option); nil is os.Chdir
	environ []string
	windows bool
}

func systemLaunch() launchEnv {
	return launchEnv{lookPath: exec.LookPath, start: startproc.Start, chdir: os.Chdir, environ: os.Environ(), windows: runtime.GOOS == "windows"}
}

// stringList is a repeatable flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, " ") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// runCommand is `fomo-agents run HARNESS [flags] [-- args...]`. It writes only to errs.
func runCommand(args []string, errs io.Writer, e env) int {
	own, passed := args, []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		own, passed = args[:i], args[i+1:]
	}
	if len(own) == 0 || !slices.Contains(agentconf.Harnesses, own[0]) {
		fmt.Fprintf(errs, "fomo-agents: run needs a harness: %s\n%s\n", strings.Join(agentconf.Harnesses, ", "), usage)
		return exitUsage
	}
	harness := own[0]
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	o := commonFlags(flags, e)
	cacheFlag(flags, o, e)
	var exe string
	var exeArgs stringList
	flags.StringVar(&exe, "exe", "", "the harness program to start (default: the one on the PATH)")
	flags.Var(&exeArgs, "exe-arg", "an argument for --exe's program, before the others (repeatable)")
	if err := flags.Parse(own[1:]); err != nil || flags.NArg() != 0 {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	code, err := runHarness(*o, harness, exe, exeArgs, passed, errs, e)
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		var u usageError
		if errors.As(err, &u) {
			return exitUsage
		}
		return exitFailed
	}
	return code
}

// runHarness places .fomo when it is missing or no longer meets the requirement, then starts the harness with it
// loaded and the orchestrator model of factory.toml. A .fomo that meets the requirement is used as it is: nothing is
// resolved, fetched or swapped under sessions already running in this checkout.
func runHarness(o options, harness, exe string, exeArgs, passed []string, errs io.Writer, e env) (int, error) {
	root, err := projectRoot("", e)
	if err != nil {
		return 0, err
	}
	e.cwd = root
	cfg, _, err := loadHostConfig(o, e)
	if err != nil {
		return 0, err
	}
	warn(errs, cfg.Warnings)
	e.lister = agentcheck.Memo(e.lister) // each harness is listed once for the model check
	// A Factory host's range is the last one install read (no lookup at a session start); only a tree outside it is placed again.
	projectCfg := cfg
	cfg, _, err = applyHost(o, e, projectCfg, modeRunKeep)
	if err != nil {
		return 0, err
	}
	if !agentproject.Meets(root, cfg, e.foldCase) {
		if cfg, _, err = applyHost(o, e, projectCfg, modeRunPlace); err != nil {
			return 0, err
		}
		if err := placeInto(o, root, cfg, harness, true, errs, e); err != nil { // the lock is free again when it returns
			return 0, err
		}
	}
	l := e.launch
	exe, exeArgs, err = findHarness(l, harness, exe, exeArgs)
	if err != nil {
		return 0, err
	}
	model := cfg.Harness[harness].Model
	args := harnessArgs(harness, root, model, passed)
	code, err := l.start(exe, append(slices.Clone(exeArgs), args...), l.environ)
	if err != nil {
		return 0, fmt.Errorf("cannot start %s: %v", exe, err)
	}
	return code, nil
}

// findHarness is the program to start for harness, with the arguments that come before the others: --exe's program when
// given, else the harness on the PATH (a wrapper script is resolved to the program it stands for).
func findHarness(l launchEnv, harness, exe string, exeArgs []string) (string, []string, error) {
	if exe != "" {
		found, err := l.lookPath(exe)
		if err != nil {
			return "", nil, fmt.Errorf("--exe: %v", err)
		}
		return found, exeArgs, nil
	}
	found, err := l.lookPath(harness)
	if err != nil {
		return "", nil, fmt.Errorf("%s is not on the PATH; give its program with --exe", harness)
	}
	program, before, err := resolveProgram(found, l.windows, l.lookPath)
	if err != nil {
		return "", nil, err
	}
	return program, append(before, exeArgs...), nil
}
