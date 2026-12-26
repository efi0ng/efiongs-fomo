// fomo-agents places the Factory's workflow package (skills and agents) into a project's own .fomo folder, with the
// models the project's factory.toml chooses. See README.md.
//
//	fomo-agents install [--project] [--config F] [--repo URL] [--cache DIR] [DIR]
//	fomo-agents check   [--project] [--config F] [DIR]
//	fomo-agents check-package [DIR]
//	fomo-agents run     claude|opencode [--exe PATH] [--exe-arg A]... [--config F] [--repo URL] [--cache DIR] [-- args...]
//	fomo-agents model   claude|opencode [--config F]
//	fomo-agents hook    session_before|session_after [--config F]
//	fomo-agents host    set [--package VALUE] [--machine] [--keep] | show
//	fomo-agents fm      setup | claude|opencode [--exe PATH] [--exe-arg A]... [--repo URL] [--cache DIR] [-- hints...]
//	fomo-agents settings --clone DIR [--clone DIR]... [--home DIR] [--temp DIR]
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

const usage = `usage: fomo-agents install [--project] [--config F] [--repo URL] [--cache DIR] [DIR]
       fomo-agents check [--project] [--config F] [DIR]
       fomo-agents check-package [DIR]
       fomo-agents run claude|opencode [--exe PATH] [--exe-arg A]... [--config F] [--repo URL] [--cache DIR] [-- args...]
       fomo-agents model claude|opencode [--config F]
       fomo-agents hook session_before|session_after [--config F]
       fomo-agents host set [--package VALUE] [--machine] [--keep]
       fomo-agents host show
       fomo-agents fm setup [--repo URL] [--cache DIR]
       fomo-agents fm claude|opencode [--exe PATH] [--exe-arg A]... [--repo URL] [--cache DIR] [-- hints...]
       fomo-agents settings --clone DIR [--clone DIR]... [--home DIR] [--temp DIR]
       fomo-agents --version`

// Exit statuses: 0 done (warnings included), 1 `check-package` found a problem, 2 a wrong command line, 3 a bad config,
// an unknown tag, a write failure or a harness that cannot be started. `run` exits with the harness's own status once it has started.
const (
	exitDone   = 0
	exitUsage  = 2
	exitFailed = 3
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, environment())) }

// env is what the tool reads from the machine, so a test can give its own.
type env struct {
	cwd, cache string
	lister     agentcheck.Lister
	foldCase   bool // paths compare without case: the file system has none (Windows, macOS)
	launch     launchEnv
	launcher   launcherEnv
	beforeLock func()   // a test's hook, run before the install lock is taken
	hostFiles  []string // where a Factory host's file may be, the user's first (machinedir.HostFiles)
	home       string   // this user's home folder (the Floor manager's place is under it)
	noRepo     bool     // the folder placed into is no project: no git ignore entry, no note about one (the Floor manager's place)
}

// gitVariables are the ones a git hook sets: they would point this tool's git at the hook's repository, not the project's.
var gitVariables = []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE"}

func environment() env {
	for _, name := range gitVariables {
		os.Unsetenv(name) // before anything runs git or copies the environment for a harness
	}
	cwd, _ := os.Getwd()
	cache, _ := machinedir.Current().Cache("agents")
	home, _ := os.UserHomeDir()
	return env{cwd: cwd, cache: cache, hostFiles: machinedir.Current().HostFiles(), home: home, lister: agentcheck.Exec(agentcheck.ListTimeout), foldCase: runtime.GOOS == "windows" || runtime.GOOS == "darwin", launch: systemLaunch(), launcher: systemLauncher()}
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	suite := "(devel)"
	if ok && info.Main.Version != "" {
		suite = info.Main.Version
	}
	return fmt.Sprintf("fomo-agents v%s (efiongs-fomo %s)", Version, suite)
}

// lockWait is how long a run waits for another run in the same project before it gives up.
const lockWait = 5 * time.Minute

// cacheKeep is how many releases of one package repository the cache keeps.
const cacheKeep = 3

type options struct {
	config, repo, cache string
}

func run(args []string, out, errs io.Writer, e env) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, usage)
		return exitUsage
	}
	if args[0] == "--version" {
		fmt.Fprintln(out, versionLine())
		return exitDone
	}
	if args[0] == "check-package" {
		return checkPackage(args[1:], out, errs, e)
	}
	if args[0] == "model" || args[0] == "hook" {
		return accountCommand(args, out, errs, e)
	}
	if args[0] == "host" {
		return hostCommand(args[1:], out, errs, e)
	}
	if args[0] == "fm" {
		return fmCommand(args[1:], out, errs, e)
	}
	if args[0] == "settings" {
		return settingsCommand(args[1:], out, errs, e)
	}
	if args[0] == "run" {
		return runCommand(args[1:], errs, e) // its own lines go to stderr: a harness's output is parsed from stdout
	}
	if args[0] != "install" && args[0] != "check" {
		fmt.Fprintf(errs, "fomo-agents: unknown command %q\n%s\n", args[0], usage)
		return exitUsage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	o := commonFlags(flags, e)
	if args[0] == "install" {
		cacheFlag(flags, o, e)
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 1 {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	var err error
	if args[0] == "install" {
		err = installProject(*o, flags.Arg(0), out, e)
	} else {
		err = checkProject(*o, flags.Arg(0), out, e)
	}
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		var u usageError
		if errors.As(err, &u) {
			return exitUsage
		}
		return exitFailed
	}
	return exitDone
}

// commonFlags declares the flags every command takes; install and run add --cache with cacheFlag. --project is still accepted: project mode is the only mode.
func commonFlags(flags *flag.FlagSet, e env) *options {
	o := &options{}
	flags.StringVar(&o.config, "config", "", "the project's factory.toml (default: the nearest one upward)")
	flags.StringVar(&o.repo, "repo", agentpkg.DefaultRepo, "the package repository")
	flags.Bool("project", true, "accepted and ignored: project mode is the only mode")
	return o
}

func cacheFlag(flags *flag.FlagSet, o *options, e env) {
	flags.StringVar(&o.cache, "cache", e.cache, "the folder the package is cloned into")
}

func loadConfig(o options, e env) (agentconf.Config, string, error) {
	path, err := agentconf.Find(o.config, e.cwd)
	if err != nil {
		return agentconf.Config{}, "", err
	}
	cfg, err := agentconf.Load(path)
	return cfg, path, err
}

// loadHostConfig is loadConfig for install and run: on a Factory host (a host file is there) the project's [agents] package
// is not read, since the host's choice is what places the package; a malformed value there must not stop the Factory's tooling.
// Every other setting is read as before. A host file that cannot be read is applyHost's to refuse, with its own words.
func loadHostConfig(o options, e env) (agentconf.Config, string, error) {
	if _, _, found, err := agentconf.ReadHost(e.hostFiles); !found && err == nil {
		return loadConfig(o, e)
	}
	path, err := agentconf.Find(o.config, e.cwd)
	if err != nil {
		return agentconf.Config{}, "", err
	}
	cfg, err := agentconf.LoadForHost(path)
	return cfg, path, err
}

// fetchRelease gets the highest release meeting req. An exact version already in the cache needs no network.
// A Factory host's choice (cfg.Origin) lists the tags even for an exact version, so a withdrawn one is refused by name.
func fetchRelease(o options, cfg agentconf.Config) (pkg agentpkg.Package, latest bool, err error) {
	req := cfg.Require()
	if tag, ok := req.Exact(); ok && cfg.Origin == "" {
		if pkg, ok := agentpkg.Cached(o.repo, tag, o.cache); ok {
			return pkg, false, nil
		}
	}
	tag, latest, err := agentpkg.Resolve(o.repo, req)
	if err != nil {
		var nm agentpkg.NoMatch
		if cfg.Origin != "" && errors.As(err, &nm) {
			err = hostRefusal{fmt.Errorf("%s: package %q: %w", cfg.Origin, cfg.Package, err)}
		}
		return pkg, false, err
	}
	pkg, err = agentpkg.Fetch(o.repo, tag, o.cache)
	return pkg, latest, err
}

func describe(tag string, latest bool) string {
	if latest {
		return fmt.Sprintf("package: %s (the latest release; factory.toml names none)", tag)
	}
	return "package: " + tag
}

func warn(out io.Writer, warnings []string) {
	for _, w := range warnings {
		fmt.Fprintln(out, w)
	}
}
