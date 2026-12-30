package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/reviewdesk"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/review/answer"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// answerCommand is the job the landing daemon's review desk starts: it takes no request, it finds the oldest started request
// without an answer on the repositories of the daemon file's [reviews] table and answers it (see internal/review/answer).
// Exit status: 0 a request was answered, 1 there was none, 2 usage.
func answerCommand(args []string, out, errs io.Writer) (int, error) {
	job, err := answerJob(args, out, errs)
	if err != nil {
		return 0, err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	return job.Do(ctx), nil
}

// answerJob is the job the command line asks for. On a central Droplet the settings folder is the Factory's own and no
// deploy key is given for all: each repository of the daemon file names its own.
func answerJob(args []string, out, errs io.Writer) (*answer.Job, error) {
	var file, settingsFrom, poolLogin, deployKeyFile string
	if err := parse("answer", args, errs, func(f *flag.FlagSet) {
		f.StringVar(&file, "daemon-file", "", "the daemon's file, whose [reviews] table lists the repositories")
		f.StringVar(&settingsFrom, "settings-from", "", "the checkout whose .env names the secrets files and the Linear login; default the working folder")
		f.StringVar(&poolLogin, "pool-login", "", "handed on to review run: the folder with this machine's pool login")
		f.StringVar(&deployKeyFile, "deploy-key-file", "", "handed on to review run: a file holding the deploy key of an ssh repo_url")
	}, "daemon-file"); err != nil {
		return nil, err
	}
	loaded, err := daemon.LoadFile(file)
	if err != nil {
		return nil, usageError(err.Error())
	}
	reviews := loaded.Host.Reviews
	if reviews == nil {
		return nil, usageError(file + " has no [reviews] table")
	}
	// review run starts in the review checkout: a path it is handed must mean what it means here
	from, err := absolute(settingsFrom, ".")
	if err != nil {
		return nil, err
	}
	if poolLogin, err = absolute(poolLogin, ""); err != nil {
		return nil, err
	}
	if deployKeyFile, err = absolute(deployKeyFile, ""); err != nil {
		return nil, err
	}
	dir, err := absolute(reviews.Dir, "") // the prompts, the config and the result are handed on from it
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	job := &answer.Job{
		Repos: reviewdesk.Repos(reviews), Marks: reviews.Marks, Dir: dir, Progress: reviews.Progress,
		Plans: func() (answer.Plans, error) { return linear.ClientFromEnv(linear.NewEnv(os.Environ(), home, from)) },
		Keys:  keysFrom(from, home, deployKeyFile), Review: reviewProcess, Run: landing.ExecRunner, Git: landing.ExecGit,
		Say: func(line string) { fmt.Fprintln(out, line) },
	}
	if s := loaded.Host.LogStore; s != nil {
		job.Store = landing.Cistore{Program: s.Program, Config: s.Config, Secrets: s.Secrets, Run: landing.ExecRunner}
	}
	job.Pass = passed(from, poolLogin, deployKeyFile)
	return job, nil
}

// absolute is path made absolute against the working folder, or def when it is empty ("" stays empty).
func absolute(path, def string) (string, error) {
	if path == "" {
		path = def
	}
	if path == "" {
		return "", nil
	}
	return filepath.Abs(path)
}

// passed are the flags handed on to review run: the settings checkout always, the daemon's own Factory release when the checkout holds one, the others when given.
func passed(from, poolLogin, deployKeyFile string) []string {
	args := []string{"--settings-from", from}
	if pkg := (landing.Env{Release: from}).DaemonPackage(); pkg != "" { // the daemon's own running release: its pods are made to take it
		args = append(args, "--host-package", pkg)
	}
	if poolLogin != "" {
		args = append(args, "--pool-login", poolLogin)
	}
	if deployKeyFile != "" {
		args = append(args, "--deploy-key-file", deployKeyFile)
	}
	return args
}

// keysFrom reads the keys the desk sends: the model key under the repository's granted secret, the way review run reads it,
// and the deploy key file given for all. Only to remove them from what the job says, posts and keeps; a repository's own
// deploy key file the job reads itself.
func keysFrom(from, home, deployKeyFile string) func(modelKeySecret string) []string {
	return func(modelKeySecret string) []string {
		var keys []string
		if modelKeySecret != "" {
			if lookup, err := secretfile.Lookup(from, os.Environ(), home); err == nil {
				keys = append(keys, lookup(modelKeySecret))
			}
		}
		if deployKeyFile != "" {
			if data, err := os.ReadFile(deployKeyFile); err == nil {
				keys = append(keys, string(data))
			}
		}
		return keys
	}
}

// reviewProcess is `review run` as this program's own child in dir (the checkout whose origin is the repository), its output to
// log. An interrupt goes on to it, so it releases its lease; its exit status is the review's. A child that could not be started
// leased nothing: status 2.
func reviewProcess(ctx context.Context, dir string, args []string, log io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(log, "review: this program's own path cannot be found:", err)
		return run.ExitUsage
	}
	cmd := command.Context(ctx, self, append([]string{"run"}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, os.Environ(), log, log
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 3 * time.Minute
	var exit *exec.ExitError
	switch err := cmd.Run(); {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		return exit.ExitCode()
	default:
		fmt.Fprintln(log, "review: could not be started:", err)
		return run.ExitUsage
	}
}
