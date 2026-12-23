package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// usageError is a mistake in the command line, not a failure of the work: exit 2.
type usageError struct{ error }

// keepable marks an error from getting the release, after which a whole tree that meets the requirement stays.
type keepable struct{ error }

func (k keepable) Unwrap() error { return k.error }

// projectRoot is the project's root in one spelling: dir (the current folder's git top level when none is given)
// with symlinks resolved, and the repository's own spelling of it. A folder inside a repository, not its top level,
// is refused: the ignore entries and the lock file are per repository.
func projectRoot(dir string, e env) (string, error) {
	if dir == "" {
		out, err := command.New("git", "-C", e.cwd, "rev-parse", "--show-toplevel").Output()
		if err != nil {
			return "", fmt.Errorf("%s is not in a git repository; give the project's folder", e.cwd)
		}
		dir = strings.TrimSpace(string(out))
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	out, err := command.New("git", "-C", root, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return root, nil // not in a repository: placed all the same, with a note
	}
	top, err := filepath.EvalSymlinks(filepath.FromSlash(strings.TrimSpace(string(out))))
	if err != nil {
		return "", err
	}
	if agentproject.PathKey(top, e.foldCase) != agentproject.PathKey(root, e.foldCase) {
		return "", usageError{fmt.Errorf("%s is inside the repository at %s, not its top level; give %s", root, top, top)}
	}
	return top, nil
}

// checkProject warns about each pointer the project lacks and each of its skills or agents that shadows one in .fomo.
// It reads the project and writes nothing.
func checkProject(o options, dir string, out io.Writer, e env) error {
	root, err := projectRoot(dir, e)
	if err != nil {
		return err
	}
	e.cwd = root
	if _, _, err := loadConfig(o, e); err != nil {
		return err
	}
	warn(out, agentproject.CheckProject(root))
	return nil
}

// installProject places the package into DIR/.fomo; see placeInto.
func installProject(o options, dir string, out io.Writer, e env) error {
	root, err := projectRoot(dir, e)
	if err != nil {
		return err
	}
	e.cwd = root
	cfg, _, err := loadConfig(o, e)
	if err != nil {
		return err
	}
	e.lister = agentcheck.Memo(e.lister) // PI is listed once for its model names and the model check
	if err := placeInto(o, root, cfg, "", false, out, e); err != nil {
		return err
	}
	return placeLauncher(root, out, e)
}

// placeInto places the package into root/.fomo. When the release cannot be got, or the file system refuses the swap,
// and a whole .fomo that meets the requirement is there, it is kept with a warning. Any other error (a package that
// lacks a skill the config asks for, a bad manifest) fails the run, with .fomo as it was. Only the models of harness
// are checked when it is not empty. With recheck, a .fomo that meets cfg by the time the lock is held (another run
// placed it) is left as it is. The lock is released on return.
func placeInto(o options, root string, cfg agentconf.Config, harness string, recheck bool, out io.Writer, e env) error {
	// Before the lock file exists and before the swap, so git never sees .fomo.lock, .fomo.new or .fomo.old.
	exclNote, err := agentproject.Exclude(root)
	if err != nil {
		return err
	}
	if e.beforeLock != nil {
		e.beforeLock()
	}
	lock, err := agentproject.AcquireLock(filepath.Join(root, agentproject.LockFile), lockWait)
	if err != nil {
		return err
	}
	defer lock.Release()
	if recheck && agentproject.Meets(root, cfg, e.foldCase) {
		return nil
	}
	pi := cfg.Harness["pi"]
	piModels := []string{pi.Model}
	for _, m := range pi.Models {
		piModels = append(piModels, m)
	}
	req := agentproject.Request{Root: root, Config: cfg, Fold: e.foldCase, PIModel: piModel(e.lister, piModels...)}
	if err := req.Recover(); err != nil {
		return err
	}
	res, pkg, latest, err := placeProject(o, req)
	if err != nil {
		var k keepable
		if !errors.As(err, &k) && !agentproject.IsRefused(err) {
			return err
		}
		// A whole tree of a release in range is kept even when it is stale (an older layout, other [agents] choices).
		rec, whole := agentproject.Current(root, e.foldCase)
		if !whole || !cfg.Require().Matches(rec.Package) {
			return err
		}
		fmt.Fprintf(out, "package: %s (kept)\nwarning: %v; keeping %s at %s, which meets the requirement\n", rec.Package, err, agentproject.Dir, rec.Package)
		if rec.Layout < agentproject.LayoutVersion {
			fmt.Fprintf(out, "warning: %s is an older layout; run install when the release can be fetched\n", agentproject.Dir)
		} else if rec.Config != agentproject.ConfigHash(cfg) {
			fmt.Fprintf(out, "warning: %s was rendered from other [agents] choices than factory.toml holds; run install when the release can be fetched\n", agentproject.Dir)
		}
		return nil
	}
	fmt.Fprintln(out, describe(pkg.Ref, latest))
	notes(out, res.Notes)
	warn(out, res.Warnings)
	warn(out, agentpkg.Prune(o.repo, o.cache, pkg.Dir, cacheKeep))
	if exclNote != "" {
		fmt.Fprintln(out, "note: "+exclNote)
	}
	state := "placed"
	if !res.Changed {
		state = "unchanged:"
	}
	fmt.Fprintf(out, "%s %d skills and %d agents in %s\n", state, res.Skills, res.Agents, filepath.Join(root, agentproject.Dir))
	warn(out, agentcheck.Check(entriesOf(res.Entries, harness), e.lister))
	return nil
}

// entriesOf keeps the entries of harness, or all of them when harness is empty.
func entriesOf(entries []agentcheck.Entry, harness string) []agentcheck.Entry {
	if harness == "" {
		return entries
	}
	var kept []agentcheck.Entry
	for _, en := range entries {
		if en.Harness == harness {
			kept = append(kept, en)
		}
	}
	return kept
}

func notes(out io.Writer, lines []string) {
	for _, n := range lines {
		fmt.Fprintln(out, "note: "+n)
	}
}

func placeProject(o options, req agentproject.Request) (res agentproject.Result, pkg agentpkg.Package, latest bool, err error) {
	if o.cache == "" {
		err = errors.New("fomo-agents: this user has no cache folder (no home folder): give --cache DIR")
		return
	}
	if pkg, latest, err = fetchRelease(o, req.Config.Require()); err != nil {
		err = keepable{err}
		return
	}
	if req.Layout, err = agentpkg.ReadLayout(pkg.Dir); err != nil {
		return
	}
	req.Package = pkg
	res, err = req.Place()
	return
}

// piModel turns a model of factory.toml into the name this machine's PI takes (agentcheck.PIModel). PI is listed only
// when one of models is an openai/ model; a listing that fails keeps them as written.
func piModel(list agentcheck.Lister, models ...string) func(string) string {
	if !slices.ContainsFunc(models, func(m string) bool { return strings.HasPrefix(m, "openai/") }) {
		return func(m string) string { return m }
	}
	listed, _ := list("pi")
	return func(m string) string { return agentcheck.PIModel(listed, m) }
}
