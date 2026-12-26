package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// newUpdater is the daemon's self-update, one for the whole daemon: the update replaces the program every project
// runs under, so it is not a project's. Nil when the daemon's file has no [update] table.
func newUpdater(file daemon.File, running interface {
	Running(ctx context.Context) ([]daemon.Job, error)
}, say func(string)) *selfupdate.Updater {
	u := file.Host.Update
	if u == nil {
		return nil
	}
	up := &selfupdate.Updater{
		Dir: file.Host.Dir, Daemon: file.Path, Program: u.Program, Setup: u.Setup, Release: u.Release, Jobs: running,
		Git: landing.ExecGit, Exec: execIn, Fill: fillCache(u.Tools), Newest: factoryNewest, Now: time.Now, Say: say, Limits: selfupdate.DefaultLimits,
	}
	for _, e := range file.Host.Projects {
		p := selfupdate.Project{Repo: e.Repo, Checkout: e.Checkout, Current: func() string { return currentTarget(e.Checkout) }}
		p.Target = currentTarget(e.Checkout)
		up.Projects = append(up.Projects, p)
		up.Kinds = append(up.Kinds, e.JobKind)
		for _, sc := range e.Schedule {
			up.Kinds = append(up.Kinds, sc.Kind)
		}
	}
	if r := file.Host.Reviews; r != nil {
		up.Kinds = append(up.Kinds, r.Kind)
	}
	return up
}

// currentTarget is the target branch the copy's factory.toml names now, "" when it cannot be read.
func currentTarget(checkout string) string {
	facts, err := queue.LoadFacts(checkout)
	if err != nil {
		return ""
	}
	return facts.Target
}

// factoryNewest is the highest Factory release this host's choice allows: its own version or range, else the Factory's range.
func factoryNewest(context.Context) (string, error) {
	return agentpkg.Highest(agentpkg.DefaultRepo, machinedir.Current().HostFiles())
}

// execIn runs a command in dir: its exit code, and its output with the error stream.
func execIn(ctx context.Context, dir string, argv ...string) (int, string) {
	cmd := command.Context(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err == nil {
		return 0, out.String()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), out.String()
	}
	return -1, err.Error()
}

// fillCache downloads the pinned programs of landing and the daemon's other tools into the user's cache, each checked
// against the pin's sha256; it gives the landing program.
func fillCache(tools []string) func(ctx context.Context, pin *manifest.Manifest) (string, error) {
	return func(ctx context.Context, pin *manifest.Manifest) (string, error) {
		cache, err := launcher.CacheRoot(os.Getenv, runtime.GOOS, os.UserHomeDir)
		if err != nil {
			return "", err
		}
		key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
		if !ok {
			return "", fmt.Errorf("no pinned programs for %s/%s", runtime.GOOS, runtime.GOARCH)
		}
		program := ""
		for _, tool := range slices.Compact(append([]string{"landing"}, tools...)) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			path, err := launcher.Default().Ensure(pin, tool, cache, key)
			if err != nil {
				return "", err
			}
			if tool == "landing" {
				program = path
			}
		}
		return program, nil
	}
}

// hostHeldNotes is the note of a box whose host choice holds it below the highest release in the Factory's range, the
// same one `fomo-agents install` says. Nothing is looked up for a box with no host package of its own.
func hostHeldNotes() []string {
	note, err := agentpkg.HeldNote(agentpkg.DefaultRepo, machinedir.Current().HostFiles(), "")
	switch {
	case err != nil:
		return []string{"could not tell whether the box's host choice holds it below the Factory's range: " + err.Error()}
	case note != "":
		return []string{strings.TrimPrefix(note, "note: ")} // the report prefixes each line
	}
	return nil
}

// releaseNotes says, for each daemon that serves several projects, which projects hold another Factory release than
// the others. The box's own choice puts one release in every copy, so this is a guard: the daemon keeps the release it runs,
// and such a project is held apart until its copy is as the others (or it has a daemon of its own).
func releaseNotes(files []daemon.File) []string {
	var lines []string
	for _, f := range files {
		if len(f.Host.Projects) < 2 {
			continue
		}
		checkouts := make([]string, len(f.Host.Projects))
		for i, e := range f.Host.Projects {
			checkouts[i] = e.Checkout
		}
		placed := selfupdate.PlacedPackages(checkouts)
		count := map[string]int{}
		for _, p := range placed {
			count[p]++
		}
		if len(count) == 1 {
			continue
		}
		common := placed[0]
		for p, n := range count {
			if n > count[common] || (n == count[common] && p < common) {
				common = p
			}
		}
		for i, e := range f.Host.Projects {
			if placed[i] != common {
				lines = append(lines, fmt.Sprintf("%s holds Factory release %s, others on daemon %s hold %s (the box's choice puts one release in every copy): %s needs its own daemon",
					e.Repo, orElse(placed[i], "(none)"), f.Name, orElse(common, "(none)"), e.Repo))
			}
		}
	}
	return lines
}
