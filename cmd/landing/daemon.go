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

A project with box = NAME (its product box) has its pull request test run by that box's job service, over the broker the
job service's file names: the daemon sends the request as the start's arguments, writes the box's stage words into its own
note and reads the job's record from the log store (it needs [logstore]). A box on another release, busy or not answering
is waited for: no status is posted and no try is used. Such a project's scheduled full suite (with a [daemon.suite] table)
and each [[daemon.check]] also run on its box; the daemon takes them from the project's copy and lists them in
<dir>/schedules.json. Each is off until the project's periods table gives its days (SWEEP_SUITE_DAYS, SWEEP_<NAME>_DAYS;
0 is off too). A run the box
cannot make is a refused one, tried again on a later day.

A [reviews] table (kind, dir, progress, and a [[reviews.repo]] for each repository: name, config, template, optionally
template_from, client_id, key_file, and the repository's own deploy_key_file with ssh_command) makes the daemon answer the reviews sessions ask for on those repositories' pull
requests, one at a time, as the job service's kind; the repository's own review settings on its default branch name the
marker and the logins, and list the App's own login. An optional [reviews.marks] table (NAME = "login") fills an @NAME@
mark in those settings, for a bot the repository would rather not name in its file; @DEV_BOT@ and @DEV_EMAIL@, where it
gives none, come from the dev_bot and dev_bot_id of the repository's factory.toml. The job of that kind runs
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
	boxes := boxJobs(file.Host)
	up := newUpdater(file, daemon.EveryJobs{Here: service, Boxes: boxes}, say)
	sup := &daemon.Supervisor{Host: file.Host, Build: projectBuilder(service, boxes, every, up), Jobs: service, Boxes: asServices(boxes), Say: say}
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
		return projectBuilder(jobService(host.Service), boxJobs(host), 30*time.Second, nil)(ctx, host, e)
	}
	return daemon.Checker{Build: build, Out: out, Notes: func(files []daemon.File) []string { return append(releaseNotes(files), hostHeldNotes()...) }, Only: project, Siblings: siblings, Desk: deskCheck}.Check(context.Background(), files)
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

func jobService(s daemon.Service) daemon.JobService {
	return daemon.JobRunner{Binary: s.Runner, Config: s.Config, Credentials: s.Credentials}
}

// projectBuilder makes a project's loop from its entry and its own factory.toml; service is the job service beside the
// daemon, and boxes are those of the product boxes. Nothing is created: the clone and
// the folders are the host's. What is built from the copy's facts and settings is built again, with no restart, when
// the loop's next pass finds the copy at another commit (see projectWiring).
func projectBuilder(service daemon.JobService, boxes map[string]*daemon.BoxJobs, every time.Duration, up *selfupdate.Updater) daemon.Builder {
	return func(_ context.Context, host daemon.Host, e daemon.Entry) (daemon.Wiring, error) {
		facts, settings, err := loadProject(e.Checkout)
		if err != nil {
			return daemon.Wiring{}, err
		}
		as := func(p githubapp.Permissions) *githubapp.Client {
			return &githubapp.Client{ClientID: e.ClientID, KeyFile: e.KeyFile, Repo: e.Repo, Permissions: p, Limit: daemon.CallLimit}
		}
		gh, pusher := as(githubapp.StatusWrite), as(githubapp.ContentsWrite)
		w := &projectWiring{e: e, host: host, gh: gh, pusher: pusher, review: &daemon.CardReview{Commits: gh.CommitMessages}}
		w.loop = daemon.New(daemon.Project{Repo: e.Repo, Dir: e.Dir, Kind: e.JobKind, Facts: facts, Settings: settings, Interval: every, Reload: w.reload,
			Box: remoteBox(host, e, boxes, gh)}, gh, pusher, service)
		loop := w.loop
		if up != nil {
			loop.Hooks.Update, loop.Hooks.Holding, loop.Hooks.Guard = up.Update, up.Holding, up.Guard
		}
		loop.Hooks.Prepare = w.review.Prepare
		var schedules func(context.Context) []string
		// The daemon file's load refuses a schedule or a box with no [logstore]. A box project's schedules are also read
		// from its copy, which may gain one without a restart.
		if (len(e.Schedule) > 0 || e.Box != "") && host.LogStore != nil {
			store := landing.Cistore{Program: host.LogStore.Program, Config: host.LogStore.Config, Secrets: host.LogStore.Secrets, Run: landing.ExecRunner}
			w.store = store
			w.records = filepath.Join(e.Dir, daemon.SweepRecords)
			w.sched = schedule.New(nil, e.LogPrefix, w.records, store, service)
			w.sched.Hold, w.sched.Now, w.sched.Say = loop.Hold, func() time.Time { return loop.Now() }, func(line string) { loop.Say(line) }
			loop.Hooks.Sweeps, schedules = w.sched.Tick, w.sched.Status
			if e.Box != "" { // the note is written by a running daemon only: a daemon check writes nothing
				loop.Hooks.Sweeps = func(ctx context.Context) (string, error) {
					if err := noteSchedules(e.Dir, w.schedules); err != nil {
						loop.Say("the schedules could not be noted: " + err.Error())
					}
					return w.sched.Tick(ctx)
				}
			}
		}
		notes, err := w.apply(facts, settings)
		if err != nil {
			return daemon.Wiring{}, err
		}
		loop.Landed = daemon.LandedBranch{GitHub: gh, Pusher: pusher, Work: e.Work, Sleep: sleepCtx}.After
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
