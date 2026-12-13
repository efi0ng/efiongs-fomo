package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// projectRoot is dir, or the git top level of the current folder when none is given.
func projectRoot(dir string, e env) (string, error) {
	if dir == "" {
		out, err := exec.Command("git", "-C", e.cwd, "rev-parse", "--show-toplevel").Output()
		if err != nil {
			return "", fmt.Errorf("%s is not in a git repository; give the project's folder", e.cwd)
		}
		dir = strings.TrimSpace(string(out))
	}
	return filepath.Abs(dir)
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

// installProject places the package into DIR/.fomo. When the release cannot be got or placed and a whole .fomo that
// meets the requirement is there, it is kept with a warning; otherwise the run fails and .fomo is as it was.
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
	key := sha256.Sum256([]byte(root))
	lock, err := agentproject.AcquireLock(filepath.Join(o.cache, "locks", hex.EncodeToString(key[:6])+".lock"), lockWait)
	if err != nil {
		return err
	}
	defer lock.Release()
	req := agentproject.Request{Root: root, Config: cfg, Fold: e.foldCase}
	if err := req.Recover(); err != nil {
		return err
	}
	res, pkg, latest, err := placeProject(o, req)
	if err != nil {
		rec, whole := agentproject.Current(root, e.foldCase)
		if !whole || !cfg.Require().Matches(rec.Package) {
			return err
		}
		fmt.Fprintf(out, "package: %s (kept)\nwarning: %v; keeping %s at %s, which meets the requirement\n", rec.Package, err, agentproject.Dir, rec.Package)
		return nil
	}
	fmt.Fprintln(out, describe(pkg.Ref, latest))
	for _, n := range res.Notes {
		fmt.Fprintln(out, "note: "+n)
	}
	warn(out, res.Warnings)
	switch note, err := agentproject.Exclude(root); {
	case err != nil:
		return err
	case note != "":
		fmt.Fprintln(out, "note: "+note)
	}
	state := "placed"
	if !res.Changed {
		state = "unchanged:"
	}
	fmt.Fprintf(out, "%s %d skills and %d agents in %s\n", state, res.Skills, res.Agents, filepath.Join(root, agentproject.Dir))
	warn(out, agentcheck.Check(res.Entries, e.lister))
	return nil
}

func placeProject(o options, req agentproject.Request) (res agentproject.Result, pkg agentpkg.Package, latest bool, err error) {
	if pkg, latest, err = fetchRelease(o, req.Config.Require()); err != nil {
		return
	}
	if req.Layout, err = agentpkg.ReadLayout(pkg.Dir); err != nil {
		return
	}
	req.Package = pkg
	res, err = req.Place()
	return
}
