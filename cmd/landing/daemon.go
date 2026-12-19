package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

const daemonUsage = `usage: landing daemon run --file FILE [--interval SECONDS] [--once]
       landing daemon check [--dir DIR]

run     one landing loop for each project of the daemon file FILE; a project that cannot run stops only itself,
        and the daemon ends with 1 only when none can. SIGTERM, SIGINT or a daemon.stop in the file's dir
        stops it once each running test is collected.
check   reads every daemon file in DIR (default $LANDING_DAEMONS, else ` + defaultDaemons + `), prints which daemon serves
        which project, each project's open pull requests and what would be done next, and writes nothing.
        Exit 1 for a project listed twice, a shared folder, job kind or log store place, or a project that cannot run.`

const defaultDaemons = "/etc/landing/daemons"

func runDaemon(args []string, out, errs io.Writer, getenv func(string) string) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, daemonUsage)
		return 0
	}
	if len(args) == 0 || (args[0] != "run" && args[0] != "check") {
		fmt.Fprintln(errs, daemonUsage)
		return landing.ExitUsage
	}
	fs := flag.NewFlagSet("landing daemon "+args[0], flag.ContinueOnError)
	fs.SetOutput(errs)
	file := fs.String("file", "", "the daemon file")
	dir := fs.String("dir", orElse(getenv("LANDING_DAEMONS"), defaultDaemons), "the folder of daemon files")
	interval := fs.Float64("interval", 30, "seconds between passes")
	once := fs.Bool("once", false, "one pass, then exit")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || (args[0] == "run" && *file == "") || *interval <= 0 {
		fmt.Fprintln(errs, daemonUsage)
		return landing.ExitUsage
	}
	if args[0] == "check" {
		return checkDaemons(*dir, out)
	}
	return startDaemon(*file, time.Duration(*interval*float64(time.Second)), *once, out)
}

func startDaemon(path string, every time.Duration, once bool, out io.Writer) int {
	say := func(text string) { fmt.Fprintf(out, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), text) }
	file, err := daemon.LoadFile(path)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	service := jobService(file.Host.Service)
	sup := &daemon.Supervisor{Host: file.Host, Build: projectBuilder(service, every), Jobs: service, Say: say}
	signals, release := interrupt.Context()
	defer release()
	go func() { // a stop collects the running test: the loops' own context stays open
		<-signals.Done()
		release()
		sup.Stop()
	}()
	say(fmt.Sprintf("daemon up: %s, %d project(s), every %s", file.Name, len(file.Host.Projects), every))
	code := sup.Run(context.Background(), once)
	if code == 0 {
		say("daemon stopped")
	}
	return code
}

func checkDaemons(dir string, out io.Writer) int {
	files, err := daemon.LoadFolder(dir)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	build := func(ctx context.Context, host daemon.Host, e daemon.Entry) (daemon.Wiring, error) {
		return projectBuilder(jobService(host.Service), 30*time.Second)(ctx, host, e)
	}
	return daemon.Checker{Build: build, Out: out}.Check(context.Background(), files)
}

func jobService(s daemon.Service) daemon.JobService {
	return daemon.JobRunner{Binary: s.Runner, Config: s.Config, Credentials: s.Credentials}
}

// projectBuilder makes a project's loop from its entry and its own factory.toml. Nothing is created: the clone and
// the folders are the host's.
func projectBuilder(service daemon.JobService, every time.Duration) daemon.Builder {
	return func(_ context.Context, host daemon.Host, e daemon.Entry) (daemon.Wiring, error) {
		facts, err := queue.LoadFacts(e.Checkout)
		if err != nil {
			return daemon.Wiring{}, err
		}
		settings, err := landing.Load(e.Checkout)
		if err != nil {
			return daemon.Wiring{}, err
		}
		as := func(p githubapp.Permissions) *githubapp.Client {
			return &githubapp.Client{ClientID: e.ClientID, KeyFile: e.KeyFile, Repo: e.Repo, Permissions: p, Limit: daemon.CallLimit}
		}
		gh, pusher := as(githubapp.StatusWrite), as(githubapp.ContentsWrite)
		loop := daemon.New(daemon.Project{Repo: e.Repo, Dir: e.Dir, Kind: e.JobKind, Facts: facts, Settings: settings, Interval: every}, gh, pusher, service)
		loop.Landed = daemon.LandedBranch{GitHub: gh, Pusher: pusher, Work: e.Work, Sleep: sleepCtx}.After
		if len(facts.Releases) > 0 {
			setReleaseHooks(loop, e, host, facts, settings, pusher)
		}
		verify := func(ctx context.Context) error {
			bot, err := gh.BotLogin(ctx)
			if err != nil {
				return err
			}
			if bot != facts.Markers.LandingBot {
				return fmt.Errorf("only %s may write landing/tests", facts.Markers.LandingBot)
			}
			_, err = gh.Token(ctx)
			return err
		}
		return daemon.Wiring{Loop: loop, Verify: verify}, nil
	}
}
