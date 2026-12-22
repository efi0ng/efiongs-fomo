package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
)

const changeFilesUsage = `usage: landing change-files WORKTREE TARGET PLAN
       landing change-files --check PATH...

A submit step ([[plan.submit]] run = ["landing", "change-files", "{worktree}", "{target}", "{plan}"]): the branch of WORKTREE against
origin/TARGET (fetched first) must carry its own change file, <changes>/PLAN.md, for each [[daemon.release]] line of the
worktree's factory.toml whose touched_by paths it changes, and each change file it adds or changes must begin with a MAJOR, MINOR
or PATCH line and have notes below it. One line is printed for each fault.
--check PATH...  only the format of the files named, for a project's own static check
exit status: 0 nothing missing, 1 a change file missing or malformed (or the branch could not be read), 2 usage or settings`

// runChangeFiles is `landing change-files`.
func runChangeFiles(args []string, out, errs io.Writer) int {
	switch {
	case len(args) == 1 && (args[0] == "--help" || args[0] == "-h"):
		fmt.Fprintln(out, changeFilesUsage)
		return 0
	case len(args) > 1 && args[0] == "--check":
		bad := 0
		for _, p := range args[1:] {
			if err := release.ReadChangeFile(p, filepath.ToSlash(p)); err != nil {
				fmt.Fprintln(out, err.Error()+".")
				bad++
			}
		}
		return exitFor(bad)
	case len(args) != 3 || strings.HasPrefix(args[0], "-"):
		fmt.Fprintln(errs, changeFilesUsage)
		return landing.ExitUsage
	}
	worktree, target, plan := args[0], args[1], args[2]
	lines, err := release.LoadLines(filepath.Join(worktree, "factory.toml"))
	if err != nil {
		fmt.Fprintln(errs, err)
		return landing.ExitUsage
	}
	changed, deleted, err := changedPaths(context.Background(), worktree, target)
	if err != nil {
		fmt.Fprintf(out, "change files: %v\n", err)
		return 1
	}
	// A deleted change file is neither a file the branch has nor a file to read.
	present := slices.DeleteFunc(slices.Clone(changed), func(p string) bool {
		return slices.Contains(deleted, p) && release.IsChangeFile(lines, p)
	})
	bad := 0
	for _, want := range release.MissingChangeFiles(lines, present, plan) {
		fmt.Fprintf(out, "change files: wip/%s changes what a release ships and has no change file: add %s (a MAJOR, MINOR or PATCH line, then the notes; see the README beside it).\n", plan, want)
		bad++
	}
	for _, p := range present {
		if !release.IsChangeFile(lines, p) {
			continue
		}
		// What is committed, not what the worktree holds: the release reads the commit.
		code, text := landing.ExecGit(context.Background(), worktree, "show", "HEAD:"+p)
		if code != 0 {
			fmt.Fprintf(out, "change files: %s cannot be read at HEAD: %s\n", p, text)
			bad++
			continue
		}
		if err := release.CheckChangeFile(p, text); err != nil {
			fmt.Fprintln(out, err.Error()+".")
			bad++
		}
	}
	return exitFor(bad)
}

func exitFor(bad int) int {
	if bad > 0 {
		return 1
	}
	return 0
}

// changedPaths are the paths the branch changes since its merge base with origin/target, which is fetched first, and
// those of them it deletes. Git's -z output is exact: a name with a quote or a non-ASCII letter is not escaped.
func changedPaths(ctx context.Context, worktree, target string) (changed, deleted []string, err error) {
	if code, text := landing.ExecGit(ctx, worktree, "fetch", "--quiet", "origin", target); code != 0 {
		return nil, nil, fmt.Errorf("could not fetch origin/%s: %s", target, text)
	}
	code, base := landing.ExecGit(ctx, worktree, "merge-base", "origin/"+target, "HEAD")
	if code != 0 {
		return nil, nil, fmt.Errorf("no merge base with origin/%s: %s", target, base)
	}
	list := func(extra ...string) ([]string, error) {
		args := append([]string{"diff", "-z", "--name-only", "--no-renames"}, extra...)
		code, text := landing.ExecGit(ctx, worktree, append(args, base+"..HEAD")...)
		if code != 0 {
			return nil, fmt.Errorf("could not read the changed files: %s", text)
		}
		var paths []string
		for _, p := range strings.Split(text, "\x00") {
			if p != "" {
				paths = append(paths, p)
			}
		}
		return paths, nil
	}
	if changed, err = list(); err != nil {
		return nil, nil, err
	}
	deleted, err = list("--diff-filter=D")
	return changed, deleted, err
}
