package words

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	landingqueue "github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

const acme, beta = "sample-acme", "sample-beta"

// boxLog is a command's log as the Monitor writes it: still running, or ended with exit 0.
func boxLog(action string, pid string, ended bool) string {
	log := "# {\"action\": \"" + action + "\", \"title\": \"t\"}\n# pid " + pid + "\n"
	if ended {
		log += "# exit 0\n"
	}
	return log
}

// centralStates are the central Droplet as the product boxes' buttons see it.
func centralStates() map[string][]sources.Result {
	young := ok("droplet", "Droplet sample-ci", boxUpSince(200*time.Second))
	silent := ok("droplet_merge", "Droplet merge run", sources.DropletMerge{})
	return map[string][]sources.Result{
		"ready":         centralUp(),
		"down":          nil,
		"starting":      {young, silent},
		"not answering": {dropletUp, silent},
		"unreadable":    {failed("droplet", "Droplet sample-ci", "no key")},
	}
}

func rowButton(v View, box string) *Action {
	for _, r := range v.Merges.Runner.Rows {
		if r.Name == "Droplet "+box {
			return r.Action
		}
	}
	return nil
}

func mergesRow(t *testing.T, v View, box string) Row {
	t.Helper()
	for _, r := range v.Merges.Runner.Rows {
		if r.Name == "Droplet "+box {
			return r
		}
	}
	t.Fatalf("no row for %s under Runner: %+v", box, v.Merges.Runner.Rows)
	return Row{}
}

func TestEachStateOfAProductBoxGivesItsRowButtonAndWarning(t *testing.T) {
	up, off := boxUpSince(5*time.Hour), sources.Droplet{}
	poweredOff := up
	poweredOff.Off = true
	unreadable := failed(sources.SourceName(sources.ProductDropletKind, acme), "Droplet "+acme, "no key")
	silentTitle, poweredTitle := "No health reading from sample-acme.", "sample-acme is down."
	running := func(action string) sources.Result {
		return commandLogs(t, map[int]bool{1: true}, boxLog(action, "1", false))
	}
	stopped := commandLogs(t, nil, boxLog("stop:box:"+acme, "1", true))
	// The Stop of one box ended while another box's Stop, started after it, runs.
	overtaken := commandLogs(t, map[int]bool{2: true}, boxLog("stop:box:"+acme, "1", true), boxLog("stop:box:"+beta, "2", false))
	// A Start after the Stop ended: the box is up again, not still stopping.
	restarted := commandLogs(t, nil, boxLog("stop:box:"+acme, "1", true), boxLog("start:box:"+acme, "2", true))
	for _, c := range []struct {
		name, central string
		box           sources.Result
		activity      sources.Result
		sub, figure   string
		button        string // label and id, "" for none
		warnings      []string
	}{
		{"off, central ready", "ready", productDroplet(acme, off), sources.Result{}, "off", "", "Start start:box:sample-acme", nil},
		{"off, central down", "down", productDroplet(acme, off), sources.Result{}, "off", "", "", nil},
		{"off, the size lookup failed", "down", productDroplet(acme, sources.Droplet{PriceUnknown: true}), sources.Result{}, "off", "", "", nil},
		{"off, central starting", "starting", productDroplet(acme, off), sources.Result{}, "off", "", "", nil},
		{"off, central not answering", "not answering", productDroplet(acme, off), sources.Result{}, "off", "", "", nil},
		{"off, central unreadable", "unreadable", productDroplet(acme, off), sources.Result{}, "off", "", "", nil},
		{"its Start runs, no Droplet yet", "ready", productDroplet(acme, off), running("start:box:" + acme), "starting…", "", "", nil},
		{"its Start runs, the Droplet made", "ready", productDroplet(acme, up), running("start:box:" + acme), "starting…", "$0.210", "", nil},
		{"up", "ready", productDroplet(acme, up), sources.Result{}, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "Stop stop:box:sample-acme", []string{silentTitle}},
		{"its Stop runs", "ready", productDroplet(acme, up), running("stop:box:" + acme), "stopping…", "$0.210", "", nil},
		{"its forced Stop runs", "down", productDroplet(acme, up), running("stop_now:box:" + acme), "stopping…", "$0.210", "", nil},
		{"stopped, still listed", "ready", productDroplet(acme, up), stopped, "stopping…", "$0.210", "", nil},
		{"stopped, still listed, another box's Stop since", "ready", productDroplet(acme, up), overtaken, "stopping…", "$0.210", "", nil},
		{"stopped and gone", "ready", productDroplet(acme, off), stopped, "off", "", "Start start:box:sample-acme", nil},
		{"started again after the stop", "ready", productDroplet(acme, up), restarted, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "Stop stop:box:sample-acme", []string{silentTitle}},
		{"up, central down", "down", productDroplet(acme, up), sources.Result{}, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "Stop… stop_now:box:sample-acme", nil},
		{"up, central starting", "starting", productDroplet(acme, up), sources.Result{}, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "", nil},
		{"up, central not answering", "not answering", productDroplet(acme, up), sources.Result{}, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "", []string{silentTitle}},
		{"up, central unreadable", "unreadable", productDroplet(acme, up), sources.Result{}, "s-4vcpu-8gb · fra1 · up 5 h 00 min", "$0.210", "", nil},
		{"powered off", "ready", productDroplet(acme, poweredOff), sources.Result{}, "down · powered off", "$0.210", "", []string{poweredTitle}},
		{"DigitalOcean unreadable", "ready", unreadable, sources.Result{}, "can't tell · no key", "", "", nil},
	} {
		changes := append(append([]sources.Result{}, centralStates()[c.central]...), c.box, boxReport(answered(nil)))
		if c.activity.Name != "" {
			changes = append(changes, c.activity)
		}
		v := decideBoxes(withBoxFile(acme, beta), append(changes, productDroplet(beta, off))...)
		row, button := mergesRow(t, v, acme), ""
		if row.Action != nil {
			button = row.Action.Label + " " + row.Action.ID
		}
		var warnings []string
		for _, title := range titles(v) {
			if strings.Contains(title, acme) {
				warnings = append(warnings, title)
			}
		}
		now := boxRow(t, v, acme)
		if row.Sub != c.sub || row.Figure != c.figure || button != c.button || !reflect.DeepEqual(warnings, c.warnings) || row.Memory != nil ||
			now.Sub != c.sub || now.Figure != c.figure || now.Action != nil || (now.Memory != nil) != (c.figure != "" && c.sub != "down · powered off") {
			t.Errorf("%s: row %q %q button %q warnings %q (Now %+v); want %q %q %q %q", c.name, row.Sub, row.Figure, button, warnings, now, c.sub, c.figure, c.button, c.warnings)
		}
		if _, offered := v.Offers()[strings.TrimPrefix(c.button[strings.Index(c.button, " ")+1:], " ")]; c.button != "" && !offered {
			t.Errorf("%s: the button is not among the offers", c.name)
		}
	}
	v := decideBoxes(withBoxFile(acme), productDroplet(acme, up))
	a := rowButton(v, acme)
	want := &Ask{"Stop sample-acme now?", "The central Droplet is down, so nobody can tell whether a job runs on sample-acme. Such a job is lost.", "Stop now", "Keep running"}
	if a == nil || !reflect.DeepEqual(a.Ask, want) || a.Busy != "Stopping…" {
		t.Errorf("the question of Stop…: %+v", a)
	}
}

func TestNoProductBoxButtonShowsBesideACommandThatConflictsOrWithNoLauncherAndTheCentralOnesKeepTheirs(t *testing.T) {
	up, off := boxUpSince(5*time.Hour), sources.Droplet{}
	setup := withBoxFile(acme, beta)
	base := append(centralUp(), productDroplet(acme, up), productDroplet(beta, off), boxReport(answered(nil)))
	offers := func(s Setup, changes ...sources.Result) string {
		return offerIDs(decideBoxes(s, append(append([]sources.Result{}, base...), changes...)...))
	}
	const all = "start:box:sample-beta stop:box:sample-acme stop:droplet"
	if got := offers(setup); got != all {
		t.Fatalf("with nothing running: %q, want %q", got, all)
	}
	for running, want := range map[string]string{
		"start:droplet": "", "stop:droplet": "", "stop_after:droplet": "", "stop_now:droplet": "", "stop_start:droplet": "",
		sources.UnreadableID: "stop:droplet",
		// A box's own command takes its buttons and no other box's Stop; no Start shows beside any command.
		"start:box:" + acme:    "stop:droplet",
		"stop:box:" + acme:     "",
		"stop_now:box:" + acme: "",
		"start:box:" + beta:    "stop:box:sample-acme stop:droplet",
		"stop:box:" + beta:     "stop:box:sample-acme",
		"drop:sample-dev-1":    "stop:box:sample-acme stop:droplet",
	} {
		got := offers(setup, inFlight(running))
		if running == "start:droplet" { // the central Droplet's own Stop of its Start
			want = "stop_start:droplet"
		}
		if running == "stop:droplet" || running == "stop_after:droplet" || running == "stop_now:droplet" || running == "stop_start:droplet" {
			want = ""
		}
		if got != want {
			t.Errorf("while %s runs: offers %q, want %q", running, got, want)
		}
	}
	if got := offers(setup, failed("activity", "Last command", "a command log folder can't be read")); strings.Contains(got, ":box:") {
		t.Errorf("with the running commands unknown: %q", got)
	}
	noLauncher := setup
	noLauncher.Runs = func(string) bool { return false }
	v := decideBoxes(noLauncher, base...)
	if got := offerIDs(v); got != "" || rowButton(v, acme) != nil || rowButton(v, beta) != nil || v.Merges.Runner.Note != "" {
		t.Errorf("with no launcher: %q %q", got, v.Merges.Runner.Note)
	}

	// Only the central Droplet's Stops go while a box's Stop runs, and the note names the boxes; status and row stay.
	quietView := decideBoxes(setup, base...)
	for name, busy := range map[string]sources.Result{
		"one box stopping":   inFlight("stop_now:box:" + acme),
		"two boxes stopping": ok("activity", "Last command", sources.Activity{RunningActions: []string{"stop:box:" + acme, "stop:box:" + beta}}),
		"a box starting":     inFlight("start:box:" + beta),
	} {
		v := decideBoxes(setup, append(append([]sources.Result{}, base...), busy)...)
		note := map[string]string{"one box stopping": "No Stop while sample-acme is stopping", "two boxes stopping": "No Stop while sample-acme and sample-beta are stopping", "a box starting": ""}[name]
		if v.Merges.Runner.Note != note || v.Merges.Runner.Status != quietView.Merges.Runner.Status || v.Now.Merging.Status != quietView.Now.Merging.Status ||
			!reflect.DeepEqual(v.Merges.Runner.Rows[0], quietView.Merges.Runner.Rows[0]) || v.Header.Rate != quietView.Header.Rate {
			t.Errorf("%s: note %q status %q row %+v", name, v.Merges.Runner.Note, v.Merges.Runner.Status, v.Merges.Runner.Rows[0])
		}
	}
	// A central Droplet that is down offers no Start beside a box's command.
	v = decideBoxes(setup, productDroplet(acme, up), inFlight("stop_now:box:"+acme))
	if got := offerIDs(v); got != "" || v.Merges.Runner.Note != "" {
		t.Errorf("the central Droplet down while a box stops: %q %q", got, v.Merges.Runner.Note)
	}

	// A press refused names the box.
	for id, want := range map[string]string{
		"start:box:" + beta:    "Can't start sample-beta while another command is running",
		"stop:box:" + acme:     "Can't stop sample-acme now: it is not available any more",
		"stop_now:box:" + acme: "Can't stop sample-acme now: it is not available any more",
	} {
		if got := Refusal(id, with(inFlight("start:droplet")), setup); got != want {
			t.Errorf("refusal of %s: %q, want %q", id, got, want)
		}
	}
}

func TestTheActivityLineNamesTheProductBox(t *testing.T) {
	log := "20261204-101500-123.log"
	for _, c := range []struct {
		action            string
		running           bool
		code              int
		text, state, note string
	}{
		{"start:box:" + acme, true, 0, "Starting sample-acme…", "running", ""},
		{"start:box:" + acme, false, 0, "sample-acme is up", "done", ""},
		{"start:box:" + acme, false, 1, "Couldn't start sample-acme", "failed", "details in the log"},
		{"stop:box:" + acme, true, 0, "Stopping sample-acme…", "running", ""},
		{"stop:box:" + acme, false, 0, "sample-acme is stopped", "done", ""},
		{"stop:box:" + acme, false, 1, "Couldn't stop sample-acme", "failed", "details in the log"},
		{"stop_now:box:" + acme, false, 0, "sample-acme is stopped", "done", ""},
	} {
		a := sources.Activity{Found: true, Action: c.action, Title: "Stop", Running: c.running, Log: log}
		if !c.running {
			a.ExitCode = exit(c.code)
		}
		got := activityView(inputs(ok("activity", "Last command", a)))
		wantLog := ""
		if c.state == "failed" {
			wantLog = log
		}
		if got == nil || got.Text != c.text || got.State != c.state || got.Note != c.note || got.Log != wantLog {
			t.Errorf("%s %v %d reads %+v", c.action, c.running, c.code, got)
		}
	}
	// A box's command that failed after the newest one started is said in its place, until another command is started.
	const failedLog, newestLog = "20261125-110000-000.log", "20261125-115000-000.log"
	for _, c := range []struct {
		name, newest string
		failedAgo    time.Duration
		want         string
	}{
		{"the newest still runs", boxLog("stop:box:"+beta, "2", false), 5 * time.Minute, "Couldn't stop sample-acme"},
		{"the newest ended well", boxLog("stop:box:"+beta, "2", true), 5 * time.Minute, "Couldn't stop sample-acme"},
		{"the newest started after it failed", boxLog("stop:box:"+beta, "2", false), 15 * time.Minute, "Stopping sample-beta…"},
		{"the newest failed too", boxLog("stop:box:"+beta, "2", false) + "# exit 1\n", 5 * time.Minute, "Couldn't stop sample-beta"},
	} {
		a, err := sources.ReadActivity([]sources.LogDir{{FS: fstest.MapFS{
			failedLog: {Data: []byte(boxLog("stop:box:"+acme, "1", false) + "# exit 1\n"), ModTime: now.Add(-c.failedAgo)},
			newestLog: {Data: []byte(c.newest), ModTime: now},
		}}}, func(pid int) bool { return pid == 2 }, now)
		if err != nil {
			t.Fatal(err)
		}
		got := activityView(inputs(ok("activity", "Last command", a)))
		if got == nil || got.Text != c.want || strings.HasPrefix(c.want, "Couldn't stop sample-acme") && (got.State != "failed" || got.Log != failedLog) {
			t.Errorf("%s: %+v, want %q", c.name, got, c.want)
		}
	}
}

func TestAPullRequestAndTheLandingLineSayTheBoxIsOffOnlyWhereATestWaitsForIt(t *testing.T) {
	const repo, off, waits = "example-org/sample-app", "waiting: sample-acme is off", "approved · merges by itself, or waits: sample-acme is off"
	setup := withBoxFile(acme)
	setup.BoxOf = map[string]string{repo: acme}
	queue := func(pr sources.OpenPull) sources.Result {
		q := queueOf(pr)
		q.Repository = "Example-Org/Sample-App"
		return ok("pulls", "Pull requests", q)
	}
	// statuses are newest first; a try is a pending status.
	with := func(pr sources.OpenPull, states ...string) sources.OpenPull {
		for _, s := range states {
			pr.Statuses = append(pr.Statuses, githubapp.Status{State: s, Description: "the landing's words", CreatedAt: now.Add(-time.Hour)})
		}
		return pr
	}
	unapproved := func() sources.OpenPull {
		pr := pull(5, "wip/plan-%d-demo", "", false)
		pr.Head.Repo.FullName = "Example-Org/Sample-App"
		return pr
	}
	approved := func() sources.OpenPull {
		pr := pull(5, "wip/plan-%d-demo", "current", false)
		pr.Head.Repo.FullName, pr.AutoMerge = "Example-Org/Sample-App", &struct{}{}
		return pr
	}
	fork, byHand := unapproved(), approved()
	fork.Head.Repo.FullName, byHand.AutoMerge = "someone-else/sample-app", nil
	conflicting, no := approved(), false
	conflicting.Mergeable = &no
	refusedUpdate := with(approved())
	refusedUpdate.Statuses = []githubapp.Status{{State: "error", Description: landingqueue.UpdateError}}
	relabelled := with(unapproved(), "error", "pending", "error", "pending")
	relabelled.LabelAt = now
	for _, c := range []struct {
		name        string
		pr          sources.OpenPull
		sub, chip   string // while the box is off
		subOn, chOn string
	}{
		{"pending", with(unapproved(), "pending"), off, "Waits its turn", "the landing's words", "Testing"},
		{"no status", unapproved(), off, "Waits its turn", "waiting for tests", "Waits its turn"},
		{"approved, no status", approved(), off, "Waits its turn", "waiting for tests", "Waits its turn"},
		{"broke, a retry left", with(unapproved(), "error", "pending"), off, "Waits its turn", "the landing's words", "Test run broke"},
		{"broke twice", with(unapproved(), "error", "pending", "error", "pending"), "the landing's words", "Test run broke", "the landing's words", "Test run broke"},
		{"broke twice, the label set since", relabelled, off, "Waits its turn", "the landing's words", "Test run broke"},
		{"a refused branch update", refusedUpdate, landingqueue.UpdateError, "Test run broke", landingqueue.UpdateError, "Test run broke"},
		{"failed", with(unapproved(), "failure", "pending"), "the landing's words", "Tests failed", "the landing's words", "Tests failed"},
		{"a fork, which the queue cannot take", fork, "waiting for tests", "Waits its turn", "waiting for tests", "Waits its turn"},
		{"passed, approved, auto-merge off", with(byHand, "success"), "approved · waiting for GitHub to merge", "Waits its turn", "approved · waiting for GitHub to merge", "Waits its turn"},
		{"passed, approved", with(approved(), "success"), waits, "Waits its turn", "approved · waiting for GitHub to merge", "Waits its turn"},
		{"passed", with(unapproved(), "success"), "waiting for your approval", "Needs your review", "waiting for your approval", "Needs your review"},
		{"a draft", pull(5, "wip/plan-%d-demo", "", true), "still a draft", "Draft", "still a draft", "Draft"},
		{"a conflict", conflicting, "approved · the branch must merge main", "Conflicts with main", "approved · the branch must merge main", "Conflicts with main"},
	} {
		for droplet, want := range map[string][2]string{"off": {c.sub, c.chip}, "up": {c.subOn, c.chOn}, "unreadable": {c.subOn, c.chOn}, "powered off": {c.subOn, c.chOn}} {
			box := map[string]sources.Result{"off": productDroplet(acme, sources.Droplet{}), "up": productDroplet(acme, boxUpSince(time.Hour)),
				"unreadable":  failed(sources.SourceName(sources.ProductDropletKind, acme), "Droplet "+acme, "no key"),
				"powered off": productDroplet(acme, sources.Droplet{Up: true, Off: true})}[droplet]
			rows := decideBoxes(setup, queue(c.pr), box).Merges.Pulls.Rows
			if len(rows) != 1 || rows[0].Sub != want[0] || rows[0].Chip != want[1] {
				t.Errorf("%s, the box %s: %+v, want %q", c.name, droplet, rows, want)
			}
		}
	}
	// A project that does not land has no test to wait for.
	q := queueOf(unapproved())
	q.Repository, q.Landing = repo, false
	if rows := decideBoxes(setup, ok("pulls", "Pull requests", q), productDroplet(acme, sources.Droplet{})).Merges.Pulls.Rows; rows[0].Sub != "waiting for tests" {
		t.Errorf("a project with no landing: %+v", rows)
	}

	// The landing line of the Now tab, for the noted test that waits for that box.
	number := 5
	for _, c := range []struct {
		name  string
		box   string
		waits bool
		want  string
	}{
		{"waits for the off box", acme, true, "plan-5-demo · " + off},
		{"runs", acme, false, "plan-5-demo · waiting for the product box: it does not answer"},
		{"waits for another box", beta, true, "plan-5-demo · waiting for the product box: it does not answer"},
	} {
		merge := ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true, Merging: true, PullRequest: &number, Box: c.box, Waits: c.waits,
			Step: "waiting for the product box: it does not answer"})
		s := withBoxFile(acme, beta)
		v := decideBoxes(s, dropletUp, merge, queue(unapproved()), productDroplet(acme, sources.Droplet{}), productDroplet(beta, boxUpSince(time.Hour)))
		if rows := v.Now.Merging.Rows; len(rows) < 2 || rows[1].Sub != c.want {
			t.Errorf("%s: %+v, want %q", c.name, rows, c.want)
		}
		if row := v.Merges.Runner.Rows[0]; strings.Contains(row.Sub, "is off") || !strings.Contains(row.Sub, "waiting for the product box") {
			t.Errorf("%s: the central Droplet's row on Merges: %+v", c.name, row)
		}
	}
}
