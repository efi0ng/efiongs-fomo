package main

import (
	"flag"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/newaccount"
)

// subcommand is one line of the usage text with the flag set it describes, so a test can keep the two in step.
type subcommand struct {
	name  string
	usage string
	flags func(*flag.FlagSet)
}

var subcommands = []subcommand{
	{"up", "dev-pod up [--config F] [--machine F] (--plan P | --quick-fix KEY --words W) --harness claude|opencode [--no-session] [--idle-minutes N] [--gpu] [--latest] [--pod-tools DIR] [--asked-by session|daemon|schedule] [--asked-for WHAT] [--json]",
		func(f *flag.FlagSet) { (&upOptions{}).define(f) }},
	{"drop", "dev-pod drop [--config F] [--machine F] NAME [--force] [--json]",
		func(f *flag.FlagSet) { (&dropOptions{}).define(f) }},
	{"list", "dev-pod list [--config F] [--machine F] [--json]",
		func(f *flag.FlagSet) { (&listOptions{}).define(f) }},
	{"target setup", "dev-pod target setup [--config F] [--machine F] --target NAME [--product repo[:root]]... [--pod-tools DIR]",
		func(f *flag.FlagSet) { (&targetOptions{setup: true}).define(f) }},
	{"target new-account", "dev-pod target new-account --user NAME --folder PATH [--exclude-defender] [--dry-run]",
		func(f *flag.FlagSet) { defineNewAccount(f, &newaccount.Request{}) }},
	{"target login", "dev-pod target login [--config F] [--machine F] --target NAME --harness claude|opencode [--pod-tools DIR]",
		func(f *flag.FlagSet) { (&targetOptions{}).define(f) }},
	{"target session", "dev-pod target session [--config F] [--machine F] --target NAME --harness claude|opencode (--plan P | --quick-fix KEY --words W) [--product repo[:root]]... [--cwd PATH] [--progress-token FILE]",
		func(f *flag.FlagSet) { (&targetOptions{session: true}).define(f) }},
}

var usage = func() string {
	lines := make([]string, 0, len(subcommands)+1)
	for _, c := range subcommands {
		lines = append(lines, c.usage)
	}
	lines = append(lines, "dev-pod --version")
	return "usage: " + strings.Join(lines, "\n       ")
}()
