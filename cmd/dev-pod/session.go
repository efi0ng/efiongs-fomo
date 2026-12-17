package main

import (
	"errors"
	"runtime"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// taskOf is what `up`'s session is for: a plan, or an issue's quick fix with the owner's words. Both are checked before
// anything is rented.
func taskOf(plan, quickFix, words string) (session.Task, error) {
	switch {
	case plan != "" && quickFix != "":
		return session.Task{}, errors.New("--plan and --quick-fix are two different tasks: give one")
	case quickFix != "":
		return session.ForQuickFix(quickFix, words)
	case words != "":
		return session.Task{}, errors.New("--words goes with --quick-fix")
	case plan == "":
		return session.Task{}, errors.New("--plan (or --quick-fix KEY --words WORDS) is needed")
	}
	return session.ForPlan(plan)
}

func newStarter(cfg config.Config, task session.Task, harness string, deps devpod.Deps, say func(string)) session.Starter {
	return session.Starter{Config: cfg, Task: task, Harness: harness, KeyFile: config.Path(cfg.SSHKeyFile), Dial: deps.Dial,
		Local: session.System{}, Windows: runtime.GOOS == "windows", Sleep: time.Sleep, Say: say}
}
