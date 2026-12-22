package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
)

// mainCheckout is the main checkout of the repository that holds dir: the parent of the shared git folder, so a run
// from one of its worktrees finds it too.
func mainCheckout(dir string) (string, error) {
	out, err := command.New("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", fmt.Errorf("%s is not in a git repository", dir)
	}
	common := strings.TrimSpace(string(out))
	if filepath.Base(common) != ".git" {
		return "", fmt.Errorf("%s: the repository has no main checkout (a bare repository)", common)
	}
	return filepath.Dir(common), nil
}

func runNew(args []string, e env) int {
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	flags.SetOutput(e.stderr)
	from := flags.String("settings-from", "", "the checkout that supplies the launcher and the App's settings")
	if err := flags.Parse(reorder(args)); err != nil {
		return exitUsage
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(e.stderr, usage)
		return exitUsage
	}
	tree, err := makeWorktree(e, flags.Arg(0), *from)
	if err != nil {
		fmt.Fprintf(e.stderr, "Not made: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(e.stdout, tree)
	return exitDone
}

func makeWorktree(e env, plan, from string) (string, error) {
	main, err := mainCheckout(e.cwd)
	if err != nil {
		return "", err
	}
	cfg, err := planconf.Load(main)
	if err != nil {
		return "", err
	}
	if from != "" {
		if from, err = filepath.Abs(from); err != nil {
			return "", err
		}
	}
	return planworktree.New(planworktree.Options{Main: main, Plan: plan, Config: cfg, SettingsFrom: from, Stderr: e.stderr})
}

// reorder puts the flags before the plan name, so `new <plan> --settings-from X` parses (the flag package stops at the
// first argument that is not a flag). A flag named in bools takes no value.
func reorder(args []string, bools ...string) []string {
	var flagsPart, rest []string
	for i := 0; i < len(args); i++ {
		if a := args[i]; strings.HasPrefix(a, "-") {
			flagsPart = append(flagsPart, a)
			if !strings.Contains(a, "=") && !slices.Contains(bools, strings.TrimLeft(a, "-")) && i+1 < len(args) {
				i++
				flagsPart = append(flagsPart, args[i])
			}
		} else {
			rest = append(rest, a)
		}
	}
	return append(flagsPart, rest...)
}
