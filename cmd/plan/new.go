package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/planworktree"
)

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
	var main, base string
	fetched := false
	tree, err := makeWorktree(e, flags.Arg(0), *from, func(m, b string) { main, base, fetched = m, b, true })
	code := exitDone
	if err != nil {
		fmt.Fprintf(e.stderr, "Not made: %v\n", err)
		code = exitFailed
	} else {
		fmt.Fprintln(e.stdout, tree)
	}
	// Last, so nothing after it buries it; a run refused before its fetch has nothing to say about the checkout.
	if fetched {
		planworktree.WarnMainCheckout(e.stderr, main, base)
	}
	return code
}

// makeWorktree makes the worktree; onFetched is called with the main checkout and base once origin's base is fetched.
func makeWorktree(e env, plan, from string, onFetched func(main, base string)) (string, error) {
	main, err := planworktree.MainCheckout(e.cwd)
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
	return planworktree.New(planworktree.Options{Main: main, Plan: plan, Config: cfg, SettingsFrom: from, Stderr: e.stderr,
		Fetched:   func() { onFetched(main, cfg.Base) },
		BeforeAdd: func() error { return turnHooksOn(e, main) }})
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
