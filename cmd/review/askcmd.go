package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
	"github.com/efi0ng/efiongs-fomo/internal/review/ask"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/preflight"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/s3"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/sigv4"
)

// askCommand asks the answering service for a pull request's review, for a machine with no pool login, and keeps the
// result and record as a local run does. With --fetch it only reads a run's record again. The exit status is ask's.
func askCommand(args []string, out, errs io.Writer) (int, error) {
	var configFile, plan, head, resultPath, settingsFrom, fetch, factoryFile string
	var pr int
	set := func(f *flag.FlagSet) {
		f.StringVar(&configFile, "config", "", "the project's review file")
		f.IntVar(&pr, "pr", 0, "the pull request to ask on")
		f.StringVar(&plan, "plan", "", "the plan's name (a plain name)")
		f.StringVar(&head, "head", "", "the commit the branch's head must be (all 40 characters)")
		f.StringVar(&resultPath, "result", "", "where the result goes; a head whose result exists is not asked again")
		f.StringVar(&settingsFrom, "settings-from", "", "the checkout whose .env names the secrets files the keys come from; default the working repository")
		f.StringVar(&factoryFile, "factory-file", "", "optional: the default branch's factory.toml, where the logins come from when the config leaves them out; default origin/<base_branch>:factory.toml")
		f.StringVar(&fetch, "fetch", "", "optional: read this run's record again instead of asking (needs only --config and --result)")
	}
	if err := parse("ask", args, errs, set, "config", "result"); err != nil {
		return 0, err
	}
	if fetch == "" && (pr == 0 || plan == "" || head == "") {
		return 0, usageError("--pr, --plan and --head are needed")
	}
	cfg, err := config.LoadWith(configFile, preflight.FactorySource(context.Background(), configFile, factoryFile))
	switch {
	case err != nil:
		return 0, usageError(err.Error())
	case !cfg.Store.Given():
		return 0, usageError("ask needs a [store] table in the config")
	case cfg.Git.RecordRef != "":
		return 0, usageError("ask keeps the record in record_dir: a config with git.record_ref has none")
	}
	if cfg, err = cfg.WithAbsRecordDir(); err != nil {
		return ask.ExitRefused, err
	}
	store, err := openStore(cfg.Store, settingsFrom)
	if err != nil {
		return ask.ExitRefused, err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	if fetch != "" {
		return fetchAgain(ctx, store, cfg, fetch, resultPath, errs)
	}
	marker := prmarker.Marker{Name: cfg.GitHub.Marker, Logins: cfg.GitHub.Logins}
	switch {
	case marker.Name == "":
		return 0, usageError("ask needs a [github] table (marker and logins) in the config")
	case !config.SafeName(plan):
		return 0, usageError("--plan is a plain name: letters, digits, . _ -")
	case !prmarker.ValidHead(head):
		return 0, usageError("--head is a full commit id (40 hex characters)")
	}
	gh, err := connectPR(ctx, settingsFrom)
	if err != nil {
		return ask.ExitRefused, err
	}
	code := ask.Run(ctx, ask.Deps{PR: gh, Store: store, Clock: client.RealClock{}, Say: func(line string) { fmt.Fprintln(errs, line) }},
		ask.Job{Marker: marker, PR: pr, Plan: plan, Head: head, ConfigFile: configFile, ResultPath: resultPath, RecordDir: cfg.RecordDir, StorePrefix: cfg.Store.Prefix})
	return code, nil
}

// fetchAgain reads a run's record into the places a local run uses.
func fetchAgain(ctx context.Context, store ask.Store, cfg config.Config, runID, resultPath string, errs io.Writer) (int, error) {
	if _, err := os.Stat(resultPath); err == nil {
		return ask.ExitRefused, fmt.Errorf("%s already exists", resultPath)
	}
	res, err := ask.Fetch(ctx, store, cfg.Store.Prefix, runID, cfg.RecordDir, resultPath)
	if err != nil {
		return ask.ExitFailed, fmt.Errorf("the record of run %s is not here: %w", runID, err)
	}
	fmt.Fprintln(errs, res.Summary())
	fmt.Fprintln(errs, "review: result in "+resultPath+", record "+cfg.RecordDir+"/"+runID)
	return ask.ExitRan, nil
}

// openStore is the bucket client with the machine's read key, from the environment, else the settings checkout's secrets
// files. A refusal names a variable, never a value.
func openStore(s config.Store, settingsFrom string) (*s3.Client, error) {
	from := settingsFrom
	if from == "" {
		from = "."
	}
	home, _ := os.UserHomeDir()
	lookup, err := secretfile.Lookup(from, os.Environ(), home)
	if err != nil {
		return nil, err
	}
	var values []string
	for _, name := range []string{s.EndpointEnv, s.BucketEnv, s.KeyIDEnv, s.SecretEnv} {
		v := lookup(name)
		if v == "" {
			return nil, errors.New(name + " (the store's setting) is set neither in the environment nor in the secrets files of " + from)
		}
		values = append(values, v)
	}
	client, err := s3.New(values[0], values[1], sigv4.Creds{KeyID: values[2], Secret: values[3]})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.EndpointEnv, err)
	}
	return client, nil
}
