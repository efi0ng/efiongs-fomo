package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/harnesssettings"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// settingsCommand writes Claude Code's and OpenCode's user settings for every clone given, on this machine.
func settingsCommand(args []string, out, errs io.Writer, e env) int {
	flags := flag.NewFlagSet("settings", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var clones listFlag
	home := flags.String("home", "", "the home folder whose settings are written (default: this user's)")
	temp := flags.String("temp", "", "the temp folder whose "+harnesssettings.Disposable+" folder is allowed (default: the system's)")
	flags.Var(&clones, "clone", "a clone on this machine, the first clone first (repeat for each; give every one)")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || len(clones) == 0 {
		fmt.Fprintf(errs, "fomo-agents: settings needs --clone for every clone on the machine\n%s\n", usage)
		return exitUsage
	}
	if *home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(errs, "fomo-agents: %v\n", err)
			return exitFailed
		}
		*home = h
	}
	if *temp == "" {
		*temp = os.TempDir()
	}
	for i, c := range clones {
		abs, err := filepath.Abs(c)
		if err != nil {
			fmt.Fprintf(errs, "fomo-agents: %v\n", err)
			return exitFailed
		}
		clones[i] = abs
	}
	changed, err := harnesssettings.Write(harnesssettings.System(*home, *temp, clones))
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: settings: %v\n", err)
		return exitFailed
	}
	for _, p := range changed {
		fmt.Fprintln(out, "changed "+p)
	}
	if len(changed) == 0 {
		fmt.Fprintln(out, "settings: nothing changed (0 of 3 files)")
	} else {
		fmt.Fprintf(out, "settings: %d of 3 files changed\n", len(changed))
	}
	return exitDone
}
