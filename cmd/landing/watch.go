package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

const watchUsage = `usage: landing watch PR [--timeout MINUTES]

Prints one line and exits: 0 landed, 1 closed or not landed, 2 still waiting, 3 stopped.
The watch ends on a result, after 30 minutes waiting for a start, or an hour from pending.
--timeout caps the whole wait in minutes; 0 gives a snapshot. The watch does not wait for the owner's approval.`

// watchArgs reads the pull request number and the optional --timeout (minutes); the flag may come before or after the number.
func watchArgs(args []string) (number int, timeout *time.Duration, err error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if name != "--timeout" {
			positional = append(positional, args[i])
			continue
		}
		if !joined {
			if i++; i >= len(args) {
				return 0, nil, fmt.Errorf("--timeout needs a number of minutes")
			}
			value = args[i]
		}
		minutes, perr := strconv.ParseFloat(value, 64)
		if perr != nil || minutes < 0 {
			return 0, nil, fmt.Errorf("--timeout %q is not a number of minutes", value)
		}
		d := time.Duration(minutes * float64(time.Minute))
		timeout = &d
	}
	if len(positional) != 1 {
		return 0, nil, fmt.Errorf("one pull request number is needed")
	}
	if number, err = strconv.Atoi(positional[0]); err != nil || number < 1 {
		return 0, nil, fmt.Errorf("%q is not a pull request number", positional[0])
	}
	return number, timeout, nil
}

// watchHost is where a watch finds its project and GitHub; a test points BaseURL at a fake.
type watchHost struct {
	cwd      string
	environ  []string
	home     string
	baseURL  string
	now      func() time.Time
	sleep    func(context.Context, time.Duration)
	setIdle  func(bool)
	topLevel func(ctx context.Context, cwd string) string
}

// gitTop is the checkout the process was started in (its git top level, else the working folder): whose .env names the App.
func gitTop(ctx context.Context, cwd string) string {
	out, err := command.Context(ctx, "git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if top := strings.TrimSpace(string(out)); err == nil && top != "" {
		return top
	}
	return cwd
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func runWatch(args []string, out, errs io.Writer) int {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	ctx, stop := interrupt.Context()
	defer stop()
	return watch(ctx, args, out, errs, watchHost{cwd: cwd, environ: os.Environ(), home: home, now: time.Now, sleep: sleepCtx,
		setIdle: queue.IdleName(), topLevel: gitTop})
}

func watch(ctx context.Context, args []string, out, errs io.Writer, h watchHost) int {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			fmt.Fprintln(out, watchUsage)
			return 0
		}
	}
	number, timeout, err := watchArgs(args)
	if err != nil {
		fmt.Fprintf(errs, "landing watch: %v\n%s\n", err, watchUsage)
		return landing.ExitUsage
	}
	stopped := func(err error) int {
		fmt.Fprintln(out, "pr_watch: STOPPED: "+err.Error())
		return queue.ExitStopped
	}
	top := h.topLevel(ctx, h.cwd)
	settings, err := githubapp.LoadSettings(top, h.environ, h.home)
	if err != nil {
		return stopped(err)
	}
	repo, err := githubapp.OriginRepo(ctx, top)
	if err != nil {
		return stopped(err)
	}
	project, err := landing.Load(top)
	if err != nil {
		return stopped(err)
	}
	client := &githubapp.Client{ClientID: settings.ClientID, KeyFile: settings.KeyFile, Repo: repo, Permissions: githubapp.WatchRead, BaseURL: h.baseURL}
	verdict := queue.Watcher{Source: client, Bot: project.BotLogin, Now: h.now, Sleep: h.sleep, SetIdle: h.setIdle}.Watch(ctx, number, timeout)
	fmt.Fprintln(out, verdict.Line)
	return verdict.Code
}
