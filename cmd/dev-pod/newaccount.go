package main

import (
	"flag"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/newaccount"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
)

// newAccountCommand is `dev-pod target new-account`: the administrator script that makes the Windows account, run on this machine.
func newAccountCommand(args []string, out io.Writer) error {
	r := newaccount.Request{Out: out}
	if _, err := parse("target new-account", args, func(f *flag.FlagSet) { defineNewAccount(f, &r) }, "user", "folder"); err != nil {
		return err
	}
	if err := r.Check(); err != nil {
		return usageError(err.Error())
	}
	ctx, stop := interrupt.Context()
	defer stop()
	return newaccount.Run(ctx, r)
}

func defineNewAccount(f *flag.FlagSet, r *newaccount.Request) {
	f.StringVar(&r.User, "user", "", "the account's user name")
	f.StringVar(&r.Folder, "folder", "", `the account's work folder, a Windows path such as C:\fomo`)
	f.BoolVar(&r.ExcludeDefender, "exclude-defender", false, "exclude the folder from Defender's scans")
	f.BoolVar(&r.DryRun, "dry-run", false, "name every part and change nothing (no administrator needed)")
}
