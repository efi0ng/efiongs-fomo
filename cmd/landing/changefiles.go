package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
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
	changed, err := changedPaths(context.Background(), worktree, target)
	if err != nil {
		fmt.Fprintf(out, "change files: %v\n", err)
		return 1
	}
	bad := 0
	for _, want := range release.MissingChangeFiles(lines, changed, plan) {
		fmt.Fprintf(out, "change files: wip/%s changes what a release ships and has no change file: add %s (a MAJOR, MINOR or PATCH line, then the notes; see the README beside it).\n", plan, want)
		bad++
	}
	for _, p := range changed {
		p = filepath.ToSlash(strings.TrimSpace(p))
		disk := filepath.Join(worktree, filepath.FromSlash(p))
		if !release.IsChangeFile(lines, p) || !fileExists(disk) {
			continue // a deleted change file has no format to refuse
		}
		if err := release.ReadChangeFile(disk, p); err != nil {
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

// changedPaths are the paths the branch changes since its merge base with origin/target, which is fetched first.
func changedPaths(ctx context.Context, worktree, target string) ([]string, error) {
	if code, text := landing.ExecGit(ctx, worktree, "fetch", "--quiet", "origin", target); code != 0 {
		return nil, fmt.Errorf("could not fetch origin/%s: %s", target, text)
	}
	code, base := landing.ExecGit(ctx, worktree, "merge-base", "origin/"+target, "HEAD")
	if code != 0 {
		return nil, fmt.Errorf("no merge base with origin/%s: %s", target, base)
	}
	code, text := landing.ExecGit(ctx, worktree, "diff", "--name-only", "--no-renames", base+"..HEAD")
	if code != 0 {
		return nil, fmt.Errorf("could not read the changed files: %s", text)
	}
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}
