package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

const daemonUsage = `usage: landing daemon run --file FILE [--interval SECONDS] [--once]
       landing daemon check [--dir DIR | --file FILE] [--project OWNER/NAME]

run     one landing loop for each project of the daemon file FILE, and one review desk when it has a [reviews] table;
        a project that cannot run stops only itself, and the daemon ends with 1 only when none of them can. SIGTERM, SIGINT or a daemon.stop in the file's dir
        stops it once each running test is collected.
check   reads every daemon file in DIR (default $LANDING_DAEMONS, else ` + defaultDaemons + `), prints which daemon serves
        which project, each project's open pull requests and what would be done next, and writes nothing.
        Also each repository whose reviews the desk answers. Exit 1 for a project or a review repository listed twice,
        a shared folder, job kind or log store place, a project that cannot run, or a review repository that cannot be answered.
        With --file and --project: only that project of that file, nothing else (the daemon's update asks the new
        program this for each project that runs now before it replaces itself).

A project's [[project.schedule]] tables (name, kind, days) start a job of the job service once in its period of days (0 is off;
none means nothing runs) and need the file's [logstore]; the project's job commands must write the log store at its log_prefix.
A schedule with task = "suite" runs the project's scheduled full suite (the job kind runs landing suite) from the UTC hour of its
factory.toml's [daemon.suite] table and files one issue when it is red.

A [reviews] table (kind, dir, progress, and a [[reviews.repo]] for each repository: name, config, template, optionally
template_from, client_id and key_file) makes the daemon answer the reviews sessions ask for on those repositories' pull
requests, one at a time, as the job service's kind; the repository's own review settings on its default branch name the
marker and the logins, and list the App's own login. An optional [reviews.marks] table (NAME = "login") fills an @NAME@
mark in those settings, for a bot the repository would rather not name in its file. The job of that kind runs
"review answer --daemon-file FILE"; its progress command is run with the plan's slug as its last argument and prints the
progress log's link on its first line (nothing: the plan has no entries).

A daemon file with an [update] table follows its projects' release tags, then the Factory package, with
these keys: program (the start path), setup (a command and its arguments) and tools (more tools for the cache). A swap ends
the daemon with exit 75, so the service manager starts the new program.`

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
	project := fs.String("project", "", "check only this project (owner/name) of --file")
	once := fs.Bool("once", false, "one pass, then exit")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || (args[0] == "run" && *file == "") || (*project != "" && *file == "") || *interval <= 0 {
		fmt.Fprintln(errs, daemonUsage)
		return landing.ExitUsage
	}
	if args[0] == "check" {
		return checkDaemons(*dir, *file, *project, out)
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
	siblings, skipped := daemon.SiblingsOf(file)
	for _, line := range skipped {
		say(line)
	}
	if refused := daemon.RefusalsTouching(file, siblings); len(refused) > 0 { // two loops must never share a folder, job kind or place
		for _, line := range refused {
			fmt.Fprintf(out, "refused: %s\n", line)
		}
		return 1
	}
	service := jobService(file.Host.Service)
	up := newUpdater(file, service, say)
	sup := &daemon.Supervisor{Host: file.Host, Build: projectBuilder(service, every, up), Jobs: service, Say: say}
	if desk := newDesk(file, service, up, every, say); desk != nil {
		sup.Desk = runDesk(desk)
	}
	if up != nil {
		up.RunningNow, up.OnSwap = sup.Running, sup.Stop
		if err := up.Begin(context.Background()); err != nil {
			say("update: could not note what runs: " + err.Error())
		}
	}
	signals, release := interrupt.Context()
	defer release()
	go func() { // a stop collects the running test: the loops' own context stays open
		<-signals.Done()
		release()
		sup.Stop()
	}()
	say(fmt.Sprintf("daemon up: %s, %d project(s), every %s", file.Name, len(file.Host.Projects), every))
	code := sup.Run(context.Background(), once)
	if up != nil && up.Swapped() {
		say("daemon replaced by its new release; the service manager starts it")
		return selfupdate.RestartExit
	}
	if code == 0 {
		say("daemon stopped")
	}
	return code
}

func checkDaemons(dir, file, project string, out io.Writer) int {
	var files, siblings []daemon.File
	var err error
	if file != "" {
		var one daemon.File
		one, err = daemon.LoadFile(file)
		files = []daemon.File{one}
		if err == nil && project != "" {
			var skipped []string
			siblings, skipped = daemon.SiblingsOf(one)
			for _, line := range skipped {
				fmt.Fprintln(out, "note: "+line)
			}
		}
	} else {
		files, err = daemon.LoadFolder(dir)
	}
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	build := func(ctx context.Context, host daemon.Host, e daemon.Entry) (daemon.Wiring, error) {
		return projectBuilder(jobService(host.Service), 30*time.Second, nil)(ctx, host, e)
	}
	return daemon.Checker{Build: build, Out: out, Notes: releaseNotes, Only: project, Siblings: siblings, Desk: deskCheck}.Check(context.Background(), files)
}

// loadProject reads a project's facts and its [landing] settings from its release copy.
func loadProject(checkout string) (queue.Facts, landing.Settings, error) {
	facts, err := queue.LoadFacts(checkout)
	if err != nil {
		return queue.Facts{}, landing.Settings{}, err
	}
	settings, err := landing.Load(checkout)
	return facts, settings, err
}

const releaseTagsIgnored = "[landing] release_tags is ignored: nothing reads it any more (the daemon's copy follows the tip of the target branch and the spend ceiling is read from it); remove it"

func jobService(s daemon.Service) daemon.JobService {
	return daemon.JobRunner{Binary: s.Runner, Config: s.Config, Credentials: s.Credentials}
}

// projectBuilder makes a project's loop from its entry and its own factory.toml. Nothing is created: the clone and
// the folders are the host's.
func projectBuilder(service daemon.JobService, every time.Duration, up *selfupdate.Updater) daemon.Builder {
	return func(_ context.Context, host daemon.Host, e daemon.Entry) (daemon.Wiring, error) {
		facts, settings, err := loadProject(e.Checkout)
		if err != nil {
			return daemon.Wiring{}, err
		}
		as := func(p githubapp.Permissions) *githubapp.Client {
			return &githubapp.Client{ClientID: e.ClientID, KeyFile: e.KeyFile, Repo: e.Repo, Permissions: p, Limit: daemon.CallLimit}
		}
		gh, pusher := as(githubapp.StatusWrite), as(githubapp.ContentsWrite)
		loop := daemon.New(daemon.Project{Repo: e.Repo, Dir: e.Dir, Kind: e.JobKind, Facts: facts, Settings: settings, Interval: every, Reload: func() (queue.Facts, landing.Settings, error) { return loadProject(e.Checkout) }}, gh, pusher, service)
		if up != nil {
			loop.Hooks.Update, loop.Hooks.Holding, loop.Hooks.Guard = up.Update, up.Holding, up.Guard
		}
		review := &daemon.CardReview{Commits: gh.CommitMessages}
		loop.Hooks.Prepare = review.Prepare
		var schedules func(context.Context) []string
		var notes []string
		if len(e.Schedule) > 0 && host.LogStore != nil { // the daemon file's load refuses a schedule with no [logstore]
			store := landing.Cistore{Program: host.LogStore.Program, Config: host.LogStore.Config, Secrets: host.LogStore.Secrets, Run: landing.ExecRunner}
			records := filepath.Join(e.Dir, daemon.SweepRecords)
			sched := schedule.New(e.Schedule, e.LogPrefix, records, store, service)
			tasks, err := scheduleTasks(e, facts, store, records, githubClients{read: gh, write: pusher}, func(line string) { loop.Say(line) })
			if err != nil {
				return daemon.Wiring{}, err
			}
			sched.Tasks = tasks
			if err := landAudits(loop, review, e, facts, tasks, gh, pusher); err != nil {
				return daemon.Wiring{}, err
			}
			sched.Hold, sched.Now, sched.Say = loop.Hold, func() time.Time { return loop.Now() }, func(line string) { loop.Say(line) }
			loop.Hooks.Sweeps, schedules = sched.Tick, sched.Status
		}
		if facts.Audit != nil && facts.Audit.Land && loop.Merger == nil {
			notes = append(notes, noAuditLands)
		}
		if settings.ReleaseTags != "" {
			notes = append(notes, releaseTagsIgnored)
		}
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
				return daemon.Lasting(fmt.Errorf("only %s may write landing/tests", facts.Markers.LandingBot))
			}
			_, err = gh.Token(ctx)
			return err
		}
		return daemon.Wiring{Loop: loop, Verify: verify, Schedules: schedules, Notes: notes}, nil
	}
}
