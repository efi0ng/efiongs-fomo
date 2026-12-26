package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker/job"
)

var droppedRe = regexp.MustCompile(`\A` + mapcaretaker.DroppedPattern + `\z`)

const runUsage = `       map-caretaker run --dir DIR (--target BRANCH --settings FILE | --project DIR) --repo URL --session FILE --secrets FILE --client-id-secret NAME --key-file-secret NAME
                     [--model-key-secret NAME] [--pod-cap-env NAME] [--model-cap-env NAME] --review PROGRAM --pool-login DIR [--deploy-key-file FILE] [--release-from DIR]
                     [--program NAME] [--trial] RUN_ID CARD [DROPPED_PR]`

// runJob is the job the box's job service starts for each audit: it never fails for a refusal or a failed audit, which it writes
// to its answer instead, and exits 2 only when it could not write the answer.
func runJob(argv []string, out, errs io.Writer) int {
	flags := flag.NewFlagSet("map-caretaker run", flag.ContinueOnError)
	flags.SetOutput(errs)
	var o job.Options
	flags.StringVar(&o.Dir, "dir", "", "the daemon's folder: the answer is left in its map-caretaker folder")
	flags.StringVar(&o.Target, "target", "", "the branch audited")
	flags.StringVar(&o.Project, "project", "", "a copy of the repository whose factory.toml names the branch audited and the settings file, in place of --target and --settings")
	flags.StringVar(&o.Repo, "repo", "", "where the box clones the project from")
	flags.StringVar(&o.Settings, "settings", "", "the map caretaker settings file, a path in the repository at the target's head")
	flags.StringVar(&o.Session, "session", "", "the review session settings, a path in the repository at the target's head")
	flags.StringVar(&o.SecretsFile, "secrets", "", "the box's secrets file")
	flags.StringVar(&o.Names.ClientID, "client-id-secret", "", "the secret that holds the GitHub App's client id")
	flags.StringVar(&o.Names.KeyFile, "key-file-secret", "", "the secret that holds the path of the App's key file")
	flags.StringVar(&o.Names.ModelKey, "model-key-secret", "", "the secret that holds the model's paid key; left out, the subscription is the only route")
	flags.StringVar(&o.PodCapEnv, "pod-cap-env", "", "the setting that holds the pod's cap in dollars, at most the session settings' own")
	flags.StringVar(&o.ModelCapEnv, "model-cap-env", "", "the setting that holds the model's cap in dollars, at most the session settings' own")
	flags.StringVar(&o.Review, "review", "", "the review program")
	flags.StringVar(&o.PoolLogin, "pool-login", "", "the pod pool login folder")
	flags.StringVar(&o.DeployKey, "deploy-key-file", "", "the repository's deploy key file")
	flags.StringVar(&o.ReleaseFrom, "release-from", "", "the daemon's release checkout, whose noted Factory release the review pod is made to take")
	flags.StringVar(&o.Program, "program", "map-caretaker", "the audit tool as the pod runs it")
	flags.BoolVar(&o.Trial, "trial", false, "the pod's submit commits and publishes nothing")
	if err := flags.Parse(argv); err != nil {
		return 2
	}
	if flags.NArg() != 2 && flags.NArg() != 3 {
		fmt.Fprintf(errs, "map-caretaker run needs the run id and the card, and may take a dropped pull request's number\n%s\n", runUsage)
		return 2
	}
	o.RunID, o.Card = flags.Arg(0), flags.Arg(1)
	if flags.NArg() == 3 {
		n, err := strconv.Atoi(flags.Arg(2))
		if !droppedRe.MatchString(flags.Arg(2)) || err != nil || n <= 0 {
			fmt.Fprintf(errs, "map-caretaker run: the third argument must be a pull request number, not %q\n", flags.Arg(2))
			return 2
		}
		o.Dropped = n
	}
	for _, f := range []struct{ name, v string }{{"--dir", o.Dir}, {"--target", o.Target + o.Project}, {"--repo", o.Repo}, {"--settings", o.Settings + o.Project}, {"--session", o.Session},
		{"--secrets", o.SecretsFile}, {"--client-id-secret", o.Names.ClientID}, {"--key-file-secret", o.Names.KeyFile}, {"--review", o.Review}, {"--pool-login", o.PoolLogin}} {
		if f.v == "" {
			fmt.Fprintf(errs, "map-caretaker run needs %s\n", f.name)
			return 2
		}
	}
	if o.Project != "" && (o.Target != "" || o.Settings != "") {
		fmt.Fprintln(errs, "map-caretaker run takes --project or --target and --settings, not both")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	say := func(line string) { fmt.Fprintln(out, line) }
	a, err := job.Run(ctx, o, job.Deps{Getenv: os.Getenv, Environ: os.Environ, Now: time.Now, Git: job.ExecGit, Launch: job.ExecLaunch, Say: say})
	if err != nil {
		fmt.Fprintf(errs, "map-caretaker run: the answer could not be written: %v\n", err)
		return 2
	}
	say(job.Summary(a))
	return 0
}
