// fomo-agents places the Factory's workflow package (skills and agents) into the work user's own harness folders and
// sets the models a project's factory.toml chooses. See README.md.
//
//	fomo-agents install [--config F] [--ref REF] [--repo URL] [--cache DIR]
//	fomo-agents install --project [--user-settings] [--config F] [--repo URL] [--cache DIR] [DIR]
//	fomo-agents check   [--config F] [--repo URL]
//	fomo-agents check   --project [--config F] [DIR]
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
	"sort"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentplace"
)

const usage = `usage: fomo-agents install [--config F] [--ref REF] [--repo URL] [--cache DIR]
       fomo-agents install --project [--user-settings] [--config F] [--repo URL] [--cache DIR] [DIR]
       fomo-agents check [--config F] [--repo URL]
       fomo-agents check --project [--config F] [DIR]
       fomo-agents --version`

// Exit statuses: 0 done (warnings included), 2 a wrong command line, 3 a bad config, an unknown tag or a write failure.
const (
	exitDone   = 0
	exitUsage  = 2
	exitFailed = 3
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, environment())) }

// env is what the tool reads from the machine, so a test can give its own.
type env struct {
	cwd, home, xdgConfig, cache string
	lister                      agentcheck.Lister
	foldCase                    bool // paths compare without case: the file system has none (Windows, macOS)
}

func environment() env {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	return env{cwd: cwd, home: home, xdgConfig: os.Getenv("XDG_CONFIG_HOME"), cache: filepath.Join(cache, "fomo-agents"), lister: agentcheck.Exec(agentcheck.ListTimeout), foldCase: runtime.GOOS == "windows" || runtime.GOOS == "darwin"}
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
	config, ref, repo, cache string
	project, userSettings    bool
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
	if args[0] != "install" && args[0] != "check" {
		fmt.Fprintf(errs, "fomo-agents: unknown command %q\n%s\n", args[0], usage)
		return exitUsage
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var o options
	flags.StringVar(&o.config, "config", "", "the project's factory.toml (default: the nearest one upward)")
	flags.StringVar(&o.repo, "repo", agentpkg.DefaultRepo, "the package repository")
	if args[0] == "install" {
		flags.StringVar(&o.ref, "ref", "", "place this ref instead of a release (to try an unreleased package)")
		flags.StringVar(&o.cache, "cache", e.cache, "the folder the package is cloned into")
	}
	flags.BoolVar(&o.project, "project", false, "install: place into the project's .fomo folder instead of the work user's folders; check: check the project's pointers to it")
	if args[0] == "install" {
		flags.BoolVar(&o.userSettings, "user-settings", false, "install --project: also write the orchestrator models into the work user's own settings")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 1 || (flags.NArg() == 1 && !o.project) || (o.project && o.ref != "") || (o.userSettings && !o.project) {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	var err error
	if args[0] == "install" && o.project {
		err = installProject(o, flags.Arg(0), out, e)
	} else if args[0] == "install" {
		err = install(o, out, e)
	} else if o.project {
		err = checkProject(o, flags.Arg(0), out, e)
	} else {
		err = check(o, out, e)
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

func loadConfig(o options, e env) (agentconf.Config, string, error) {
	path, err := agentconf.Find(o.config, e.cwd)
	if err != nil {
		return agentconf.Config{}, "", err
	}
	cfg, err := agentconf.Load(path)
	return cfg, path, err
}

func check(o options, out io.Writer, e env) error {
	cfg, _, err := loadConfig(o, e)
	if err != nil {
		return err
	}
	tag, latest, err := agentpkg.Resolve(o.repo, cfg.Require())
	if err != nil {
		return err
	}
	fmt.Fprintln(out, describe(tag, latest))
	warn(out, agentcheck.Check(entries(cfg), e.lister))
	return nil
}

func install(o options, out io.Writer, e env) error {
	cfg, path, err := loadConfig(o, e)
	if err != nil {
		return err
	}
	var pkg agentpkg.Package
	ref, latest := o.ref, false
	if ref != "" {
		fmt.Fprintf(out, "warning: placing ref %s, which is not a release; only a vX.Y.Z tag is meant for a pod\n", ref)
		pkg, err = agentpkg.Fetch(o.repo, ref, o.cache)
	} else {
		pkg, latest, err = fetchRelease(o, cfg.Require())
	}
	if err != nil {
		return err
	}
	ref = pkg.Ref
	layout, err := agentpkg.ReadLayout(pkg.Dir)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, describe(ref, latest))
	for _, h := range cfg.Unlisted {
		fmt.Fprintf(out, "note: agents.%s sets models but %s is not in agents.harnesses; its defaults are placed\n", h, h)
	}
	res, err := agentplace.Install(agentplace.Request{
		PackageDir: pkg.Dir, Layout: layout, Config: cfg,
		Dirs: agentplace.DefaultDirs(e.home, e.xdgConfig), Project: filepath.Dir(path),
	})
	for _, n := range res.Notes {
		fmt.Fprintln(out, "note: "+n)
	}
	for _, r := range res.Removed {
		fmt.Fprintln(out, "removed: "+r)
	}
	fmt.Fprintf(out, "placed %d skills and %d agents (for %d harnesses)\n", res.Skills, res.Agents, len(agentconf.Harnesses))
	if err == nil {
		warn(out, agentpkg.Prune(o.repo, o.cache, pkg.Dir, cacheKeep))
	}
	warn(out, agentcheck.Check(res.Entries, e.lister))
	return err
}

// fetchRelease gets the highest release meeting req. An exact version already in the cache needs no network.
func fetchRelease(o options, req agentconf.Requirement) (pkg agentpkg.Package, latest bool, err error) {
	if tag, ok := req.Exact(); ok {
		if pkg, ok := agentpkg.Cached(o.repo, tag, o.cache); ok {
			return pkg, false, nil
		}
	}
	tag, latest, err := agentpkg.Resolve(o.repo, req)
	if err != nil {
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

// entries lists every model the config chooses, in a fixed order.
func entries(cfg agentconf.Config) []agentcheck.Entry {
	var list []agentcheck.Entry
	for _, h := range agentconf.Harnesses {
		c := cfg.Harness[h]
		if c.Model != "" {
			list = append(list, agentcheck.Entry{Harness: h, Model: c.Model})
		}
		names := make([]string, 0, len(c.Models))
		for name := range c.Models {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			list = append(list, agentcheck.Entry{Harness: h, Agent: name, Model: c.Models[name]})
		}
	}
	return list
}
