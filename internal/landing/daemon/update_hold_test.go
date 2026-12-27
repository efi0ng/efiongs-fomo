package daemon

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An update that is due holds the loop back from a new test; once it ends the test starts.
func TestAHoldStartsNoNewTestUntilItEnds(t *testing.T) {
	r := newRig(t)
	r.readyToTest()
	holding := true
	r.loop.Hooks.Holding = func() bool { return holding }
	r.mustPass()
	if len(r.jobs.started) != 0 {
		t.Fatalf("started %v during a hold", r.jobs.started)
	}
	holding = false
	r.mustPass()
	if len(r.jobs.started) != 1 {
		t.Fatalf("started %v after the hold", r.jobs.started)
	}
}

// A hold does not touch a test that runs: it is collected as always.
func TestAHoldLetsARunningTestEnd(t *testing.T) {
	r := newRig(t)
	r.start()
	r.loop.Hooks.Holding = func() bool { return true }
	r.jobs.end(job7, 0)
	r.result(job7, counted(head7, sha('b')))
	r.mustPass()
	if r.exists("landing.json") {
		t.Fatal("the finished test was not collected under a hold")
	}
}

// Running lists only the projects whose loop runs: a project that could not start is not among them.
func TestRunningNamesOnlyTheProjectsThatRun(t *testing.T) {
	good := newRig(t)
	log := &said{}
	var seen []string
	var sup *Supervisor
	good.loop.Hooks.StartUp = func(context.Context) (string, error) { seen = sup.Running(); return "", nil }
	sup = daemonOf(t, log, map[string]func() (Wiring, error){repoA.Repo: ready(good), repoB.Repo: badCredentials})
	good.loop.Sleep = good.sleeper(sup, 1)
	sup.Run(context.Background(), true)
	if strings.Join(seen, ",") != repoA.Repo {
		t.Fatalf("running %v, want only %s", seen, repoA.Repo)
	}
	if len(sup.Running()) != 0 {
		t.Fatalf("running %v after the daemon ended", sup.Running())
	}
}

const goodUpdate = "[update]\nrelease = \"/srv/d/app\"\nprogram = \"/srv/d/landing\"\nsetup = [\"sudo\", \"-n\", \"setup-box\"]\ntools = [\"cistore\"]\n"

func TestTheUpdateTableIsOptionalButWholeWhenGiven(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.toml")
	body := "dir = \"/srv/d\"\n" + goodHost + projectToml("acme/widgets", "w")
	for name, c := range map[string]struct{ table, want string }{
		"missing setup":   {strings.Replace(goodUpdate, "setup = [\"sudo\", \"-n\", \"setup-box\"]\n", "", 1), "[update] setup is missing"},
		"missing release": {strings.Replace(goodUpdate, "release = \"/srv/d/app\"\n", "", 1), "[update] release is missing"},
		"empty release":   {strings.Replace(goodUpdate, "/srv/d/app", "", 1), "[update] release is empty"},
		"missing tools":   {strings.Replace(goodUpdate, "tools = [\"cistore\"]\n", "", 1), "[update] tools is missing"},
		"empty program":   {strings.Replace(goodUpdate, "/srv/d/landing", "", 1), "program and setup must not be empty"},
		"unknown key":     {goodUpdate + "every = 5\n", "unknown key update.every"},
		"empty setup arr": {strings.Replace(goodUpdate, `["sudo", "-n", "setup-box"]`, "[]", 1), "program and setup must not be empty"},
	} {
		write(t, path, body+"\n"+c.table)
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	write(t, path, body+"\n"+goodUpdate)
	f, err := LoadFile(path)
	if err != nil || f.Host.Update == nil || f.Host.Update.Program != "/srv/d/landing" || len(f.Host.Update.Setup) != 3 || f.Host.Update.Tools[0] != "cistore" {
		t.Fatalf("a sound file: %+v, %v", f, err)
	}
	write(t, path, body)
	if f, err := LoadFile(path); err != nil || f.Host.Update != nil {
		t.Fatalf("a file with no table: %+v, %v", f, err)
	}
}

// The update asks the new program about one project of one file: its own block and its own exit code, no refusals.
func TestCheckOfOneProjectSaysOnlyThatProject(t *testing.T) {
	r := newRig(t)
	loaded := files(t, map[string]string{"a": projectToml("acme/widgets", "w") + projectToml("acme/gadgets", "g")})
	build := func(_ context.Context, _ Host, e Entry) (Wiring, error) {
		if e.Repo == "acme/gadgets" {
			return Wiring{}, os.ErrPermission
		}
		return Wiring{Loop: r.loop}, nil
	}
	for repo, want := range map[string]int{"acme/widgets": 0, "acme/gadgets": 1, "acme/none": 1} {
		var out bytes.Buffer
		if code := (Checker{Build: build, Out: &out, Only: repo}).Check(context.Background(), loaded); code != want {
			t.Errorf("%s: exit %d, want %d\n%s", repo, code, want, out.String())
		}
		if repo == "acme/widgets" && strings.Contains(out.String(), "gadgets") {
			t.Errorf("the other project is in the report:\n%s", out.String())
		}
	}
}

// A loop takes its guard before it starts a test and gives it back after: the hold cannot be set between the two.
func TestALoopHoldsItsGuardThroughTheStartOfATest(t *testing.T) {
	r := newRig(t)
	r.readyToTest()
	held, taken, given := true, 0, 0
	startedWhenGiven := -1
	r.loop.Hooks.Guard = func() (func(), bool) {
		if held {
			return nil, true
		}
		taken++
		return func() { given++; startedWhenGiven = len(r.jobs.started) }, false
	}
	r.mustPass()
	if taken != 0 || len(r.jobs.started) != 0 {
		t.Fatalf("started %v under a hold", r.jobs.started)
	}
	held = false
	r.mustPass()
	if taken != 1 || given != 1 || startedWhenGiven != 1 {
		t.Fatalf("guard taken %d, given %d, jobs started when it was given %d", taken, given, startedWhenGiven)
	}
}
