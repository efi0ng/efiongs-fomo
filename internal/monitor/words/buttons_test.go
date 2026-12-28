package words

import (
	"sort"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func offerIDs(v View) string {
	var ids []string
	for id := range v.Offers() {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, " ")
}

func inFlight(action string) sources.Result {
	return ok("activity", "Last command", sources.Activity{Action: action, Running: true, Found: true})
}

func mergingOn(number int, step string) sources.Result {
	return ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true, Merging: true, PullRequest: &number, Step: step})
}

func TestTheRunnerButtonsFollowWhatTheDropletIsDoing(t *testing.T) {
	silent := ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: false})
	cases := []struct {
		name string
		in   []sources.Result
		want string
		note string
	}{
		{"the Droplet down: a Start", nil, "start:droplet", ""},
		{"a Start runs: no other Start", []sources.Result{inFlight("start:droplet")}, "", "Starting the Droplet…"},
		{"a Droplet that cannot be read offers nothing", []sources.Result{failed("droplet", "Droplet", "no")}, "", ""},
		{"no Droplet listed: nothing to start", []sources.Result{{Name: "droplet", Label: "Droplet", Absent: true}}, "", ""},
		{"the Droplet merging: Stop after this run, or Stop now after asking", []sources.Result{dropletUp, mergingOn(5, "")}, "stop_after:droplet stop_now:droplet", ""},
		{"stopping after this run: only Stop now meanwhile", []sources.Result{dropletUp, mergingOn(5, ""), inFlight("stop_after:droplet")}, "stop_now:droplet", "Stopping the Droplet…"},
		{"the Droplet up and answering, idle: Stop", []sources.Result{dropletUp, dropletIdle()}, "stop:droplet", ""},
		{"the Droplet starting: Stop ends the start, after asking", []sources.Result{dropletUp, dropletIdle(), inFlight("start:droplet")}, "stop_start:droplet", "The Droplet is starting… not ready yet"},
		{"the Droplet up but not answering: Stop now, after asking", []sources.Result{dropletUp, silent}, "stop_now:droplet", "The Droplet is up but not answering"},
	}
	for _, c := range cases {
		view := decide(c.in...)
		if got := offerIDs(view); got != c.want || view.Merges.Runner.Note != c.note {
			t.Errorf("%s: offers %q note %q, want %q %q", c.name, got, view.Merges.Runner.Note, c.want, c.note)
		}
	}
	offers := decide(dropletUp, mergingOn(5, "")).Offers()
	if ask := offers["stop_now:droplet"].Ask; ask == nil || !strings.Contains(ask.Detail, "The merge run for #5 is abandoned") || offers["stop_now:droplet"].Tone != "quiet" {
		t.Errorf("Stop now must ask what it abandons: %+v", offers["stop_now:droplet"])
	}
	if ask := offers["stop_now:droplet"].Ask; ask == nil || strings.Contains(ask.Detail, "left running") || !strings.Contains(ask.Detail, "lease removes") {
		t.Errorf("a stopped landing's lease removes its machine: the ask no longer says one may be left running: %+v", ask)
	}
	if offers := decide().Offers(); offers["start:droplet"].Hint != "$0.0089 an hour" || offers["start:droplet"].Tone != "go" {
		t.Errorf("Start on the Droplet says what it costs: %+v", offers["start:droplet"])
	}
	if a := decide(dropletUp, dropletIdle(), inFlight("start:droplet")).Offers()["stop_start:droplet"]; a.Ask == nil || a.Ask.Confirm != "Stop and remove" {
		t.Errorf("ending a Start asks first: %+v", a)
	}
}

func TestARefusedPressSaysWhyInPlainWords(t *testing.T) {
	asked := func(id string, changes ...sources.Result) string { return Refusal(id, with(changes...), listed) }
	for _, c := range []struct{ got, want string }{
		{asked("stop:droplet"), "Can't stop the Droplet now: it is not available any more"},
		{asked("stop_after:droplet", dropletUp, inFlight("start:droplet")), "Can't stop the Droplet while it is starting"},
		{asked("stop_now:droplet", dropletUp, ok("droplet_merge", "m", sources.DropletMerge{})), "Can't stop the Droplet while it is not answering"},
		{asked("start:droplet", inFlight("stop:droplet")), "Can't start the Droplet while another command is running"},
		{asked("start:droplet"), "Can't start the Droplet now: it is not available any more"},
		{asked("remove:runpod:m1"), "Can't remove the machine now: it is not available any more"},
		{asked("deploy:v1.4.0"), "That isn't available now"},
	} {
		if c.got != c.want {
			t.Errorf("refusal %q, want %q", c.got, c.want)
		}
	}
}

func removable(view View) string {
	var ids []string
	for id := range view.Offers() {
		if strings.HasPrefix(id, "remove:") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, " ")
}

func TestRemovalIsOfferedOnlyForMachinesAWarningNamesAPoolPodOnlyWhenIdleAndNeverOneInUse(t *testing.T) {
	stopped := removeOnly(machine("landing", sources.Stopped, 600), "s")
	pool := removeOnly(machine("review", sources.Stopped, 900), "p")
	pool.Name = "sample-ci-review-1"
	ci := removeOnly(machine("landing", sources.Running, 900), "i")

	if got := removable(decide(machines(stopped, pool))); got != "remove:runpod:s" {
		t.Errorf("offered %q: the stopped landing machine, never the pool pod", got)
	}
	if got := removeActions([]sources.Machine{pool}); len(got) != 0 {
		t.Errorf("even a pool pod a warning named is not offered for removal: %v", got)
	}
	if got := removable(decide(machines(pool))); got != "" {
		t.Errorf("a pool pod no warning names is not offered: %q", got)
	}
	idleFor := func(seconds int64) sources.Result {
		return poolOf(sources.PoolPod{Name: pool.Name, Provider: "runpod", AgeS: 3600, IdleS: seconds})
	}
	if got := removable(decide(machines(pool), idleFor(31*60))); got != "remove:runpod:p" {
		t.Errorf("a review pod idle past 30 minutes, not leased, is named by a warning and offered, and only that machine: %q", got)
	}
	for name, reading := range map[string]sources.Result{"idle 29 minutes": idleFor(29 * 60), "leased": poolOf(leased(pool.Name, "plan-1-x", 3600)),
		"the pool not answering": failed("pool", "Review pool", "no answer")} {
		if got := removable(decide(machines(pool), reading)); got != "" {
			t.Errorf("a review pod %s is never removed from here: %q", name, got)
		}
	}
	if got := removable(decide(dropletUp, mergingOn(5, ""), machines(ci))); got != "" {
		t.Errorf("the landing's pod during its merge run: %q", got)
	}
	if got := removable(decide(machines(ci))); got != "remove:runpod:i" {
		t.Errorf("the landing's pod with no merge run is doing nothing: %q", got)
	}
	two := decide(machines(removeOnly(stopped, "a"), removeOnly(stopped, "b")))
	if got := removable(two); got != "remove:runpod:a remove:runpod:b" || two.Offers()["remove:runpod:a"].Label != "Remove RunPod RTX 4090…" {
		t.Errorf("one button for each machine a warning names, each saying which: %q %q", got, two.Offers()["remove:runpod:a"].Label)
	}
}

func removeOnly(m sources.Machine, id string) sources.Machine { m.ID = id; return m }

func TestTheActivityLineSaysWhereTheLastCommandStandsAndPointsAtItsLogWhenItFailed(t *testing.T) {
	cmd := func(action, title string, running bool, exit *int, last string) sources.Result {
		return ok("activity", "Last command", sources.Activity{Found: true, Action: action, Title: title, Running: running, ExitCode: exit, LastLine: last, Log: "20261204-101500-123.log"})
	}
	for _, c := range []struct {
		in                     sources.Result
		text, state, note, log string
	}{
		{cmd("stop:droplet", "Stop", true, nil, ""), "Stopping the Droplet…", "running", "", ""},
		{cmd("stop:droplet", "Stop", false, exit(0), ""), "The Droplet is stopped", "done", "", ""},
		{cmd("remove:runpod:a", "Remove machine", false, exit(0), ""), "The machine is removed", "done", "", ""},
		{cmd("stop_start:droplet", "Stop", false, exit(3), ""), "Something was left in DigitalOcean", "failed", "see the log", "20261204-101500-123.log"},
		{cmd("stop_start:droplet", "Stop", false, exit(4), ""), "The Droplet is ready, so nothing was stopped", "failed", "press Stop again", "20261204-101500-123.log"},
		{cmd("some:thing", "Fix it", false, exit(0), ""), "Fix it: done", "done", "", ""},
	} {
		got := activityView(inputs(c.in))
		if got == nil || got.Text != c.text || got.State != c.state || got.Note != c.note || got.Log != c.log {
			t.Errorf("%v reads %+v, want %s %s %s %s", c.in.Value, got, c.text, c.state, c.note, c.log)
		}
	}
	if activityView(inputs()) != nil {
		t.Error("no command has run: no line")
	}
}

// A computer shows only the buttons it can run: none where it runs none, and a Mac's project buttons only where the launcher is there.
func TestOnlyTheButtonsThisComputerCanRunAreShownAndOffered(t *testing.T) {
	setup := listed
	was := func(s Setup, changes ...sources.Result) string {
		return offerIDs(Decide(with(changes...), now, 0, s))
	}
	if got := was(setup, dropletUp, dropletIdle()); got != "stop:droplet" {
		t.Fatalf("with every button runnable the idle Droplet offers %q", got)
	}
	setup.Runs = func(id string) bool { return id != "stop:droplet" }
	if got := was(setup, dropletUp, dropletIdle()); got != "" {
		t.Errorf("a button this computer cannot run is offered: %q", got)
	}
	setup.Runs = func(id string) bool { return id == "stop:droplet" }
	if got := was(setup, dropletUp, dropletIdle()); got != "stop:droplet" {
		t.Errorf("the one runnable button is not offered: %q", got)
	}
	setup.ReadOnly = true
	if got := was(setup, dropletUp, dropletIdle()); got != "" {
		t.Errorf("a read-only computer offers %q", got)
	}
}
