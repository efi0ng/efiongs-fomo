package daemon

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

const logStore = "[logstore]\nprogram = \"/p\"\nconfig = \"/c\"\n"

func scheduleToml(name, kind, days string) string {
	text := "[[project.schedule]]\n"
	for _, kv := range [][2]string{{"name", name}, {"kind", kind}} {
		if kv[1] != "" {
			text += kv[0] + " = \"" + kv[1] + "\"\n"
		}
	}
	if days != "" {
		text += "days = " + days + "\n"
	}
	return text
}

func TestABadScheduleSettingIsRefusedByNameAndASoundOneLoads(t *testing.T) {
	project := projectToml("acme/widgets", "w")
	for name, c := range map[string]struct{ text, want string }{
		"no log store":    {project + scheduleToml("nightly", "w-nightly", "1"), "needs the daemon's [logstore]"},
		"missing days":    {logStore + project + scheduleToml("nightly", "w-nightly", ""), "[[project.schedule]] 1: days is missing"},
		"missing kind":    {logStore + project + scheduleToml("nightly", "", "1"), "[[project.schedule]] 1: kind is missing"},
		"missing name":    {logStore + project + scheduleToml("", "w-nightly", "1"), "[[project.schedule]] 1: name is missing"},
		"unknown key":     {logStore + project + scheduleToml("nightly", "w-nightly", "1") + "hour = 3\n", "unknown key project.schedule.hour"},
		"doubled name":    {logStore + project + scheduleToml("nightly", "w-a", "1") + scheduleToml("nightly", "w-b", "1"), "schedule name nightly is listed twice"},
		"doubled kind":    {logStore + project + scheduleToml("a", "w-nightly", "1") + scheduleToml("b", "w-nightly", "2"), "schedule job kind w-nightly is listed twice"},
		"negative days":   {logStore + project + scheduleToml("nightly", "w-nightly", "-1"), "days is -1"},
		"unusable kind":   {logStore + project + scheduleToml("nightly", "W Nightly", "1"), `kind "W Nightly"`},
		"unusable name":   {logStore + project + scheduleToml("../up", "w-nightly", "1"), `name "../up"`},
		"too long a kind": {logStore + project + scheduleToml("nightly", strings.Repeat("k", 56), "1"), "at most 55"},
	} {
		path := filepath.Join(t.TempDir(), "d.toml")
		write(t, path, "dir = \"/srv/d\"\n"+goodJobs+c.text)
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
	path := filepath.Join(t.TempDir(), "d.toml")
	write(t, path, "dir = \"/srv/d\"\n"+goodJobs+logStore+project+scheduleToml("nightly", "w-nightly", "1")+scheduleToml("weekly", "w-weekly", "0")+projectToml("acme/gadgets", "g"))
	f, err := LoadFile(path)
	if err != nil || len(f.Host.Projects[0].Schedule) != 2 || f.Host.Projects[0].Schedule[1].Days != 0 || len(f.Host.Projects[1].Schedule) != 0 {
		t.Fatalf("a sound file: %+v, %v", f, err)
	}
}

func TestAScheduleKindUsedByAnotherProjectOrAsATestKindIsRefused(t *testing.T) {
	w := projectToml("acme/widgets", "w") + scheduleToml("nightly", "shared-kind", "1")
	g := projectToml("acme/gadgets", "g") + scheduleToml("nightly", "shared-kind", "1")
	loaded := files(t, map[string]string{"a": logStore + w, "b": logStore + g})
	if got := strings.Join(Refusals(loaded), "\n"); !strings.Contains(got, "job kind shared-kind is shared by a: acme/widgets and b: acme/gadgets") {
		t.Errorf("refusals %q", got)
	}
	own := projectToml("acme/widgets", "w") + scheduleToml("nightly", "w-test", "1") // its own test kind
	if got := Refusals(files(t, map[string]string{"a": logStore + own})); len(got) != 1 {
		t.Errorf("a schedule that starts the test kind: %v", got)
	}
}

func TestAJobCommandThatWritesAnotherPlaceThanTheProjectsLogPrefixIsRefused(t *testing.T) {
	cfg := func(kinds map[string][]string) jobs.Config {
		c := jobs.Config{Kinds: map[string]jobs.Kind{}}
		for name, command := range kinds {
			c.Kinds[name] = jobs.Kind{Command: command}
		}
		return c
	}
	entry := Entry{Repo: "acme/widgets", JobKind: "w-test", LogPrefix: "w", Schedule: []Schedule{{Name: "n", Kind: "w-suite", Days: 1}, {Name: "c", Kind: "w-check", Days: 1}}}
	for name, c := range map[string]struct {
		kinds map[string][]string
		want  int
	}{
		"both name the place":      {map[string][]string{"w-test": {"/bin/landing", "test", "--log-prefix", "w"}, "w-suite": {"/bin/landing", "suite", "--log-prefix=w"}, "w-check": {"/bin/check"}}, 0},
		"a test with no place":     {map[string][]string{"w-test": {"/bin/landing", "test", "--dir", "/d"}}, 1},
		"another place":            {map[string][]string{"w-suite": {"/bin/landing", "suite", "--log-prefix", "other"}}, 1},
		"a check that names none":  {map[string][]string{"w-check": {"/bin/check", "--all"}}, 0},
		"a check naming another":   {map[string][]string{"w-check": {"/bin/check", "--log-prefix", "x"}}, 1},
		"a kind the file lacks":    {map[string][]string{}, 0},
		"the root is a clean path": {map[string][]string{"w-test": {"landing.exe", "test", "--log-prefix", "w/./"}}, 0},
		"one dash with a value":    {map[string][]string{"w-test": {"/bin/landing", "test", "-log-prefix=w"}}, 0},
		"one dash, next word":      {map[string][]string{"w-test": {"/bin/landing", "test", "-log-prefix", "w"}}, 0},
		"a mixed last one wins":    {map[string][]string{"w-test": {"/bin/landing", "test", "-log-prefix", "other", "--log-prefix=w"}}, 0},
		"the last flag decides":    {map[string][]string{"w-test": {"/bin/landing", "test", "--log-prefix", "w", "--log-prefix", "other"}}, 1},
	} {
		if got := PlaceRefusals(cfg(c.kinds), entry); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	root := entry
	root.LogPrefix = "."
	if got := PlaceRefusals(cfg(map[string][]string{"w-test": {"/bin/landing", "test"}}), root); len(got) != 0 {
		t.Errorf("the root place with no flag: %v", got)
	}
	if got := PlaceRefusals(cfg(map[string][]string{"w-test": {"/bin/landing", "test", "--log-prefix", "w"}}), entry); len(got) != 0 {
		t.Errorf("%v", got)
	}
	if got := PlaceRefusals(cfg(map[string][]string{"w-test": {"/bin/landing", "test", "--log-prefix", "w"}}), root); len(got) != 1 || !strings.Contains(got[0], `writes the log store at "w", not at its log_prefix "."`) {
		t.Errorf("%v", got)
	}
}

func TestCheckSaysEachScheduleAndRefusesAProjectWhosePlaceDiffers(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "jobs.toml")
	write(t, config, "grace_seconds = 5\nlog_dir = \"/l\"\n[broker]\nurl = \"u\"\ncredentials_file = \"c\"\n[kinds.w-test]\ncommand = [\"/bin/landing\", \"test\", \"--log-prefix\", \"elsewhere\"]\ndir = \"/d\"\ntime_limit_seconds = 60\n")
	f := files(t, map[string]string{"a": logStore + projectToml("acme/widgets", "w") + scheduleToml("nightly", "w-nightly", "1")})[0]
	f.Host.Service.Config = config
	build := func(context.Context, Host, Entry) (Wiring, error) {
		return Wiring{Loop: r.loop, Schedules: func(context.Context) []string {
			return []string{"schedule nightly: last never; every 1 days, next due 2026-12-19"}
		}}, nil
	}
	var out bytes.Buffer
	if code := (Checker{Build: build, Out: &out}).Check(context.Background(), []File{f}); code != 1 || !strings.Contains(out.String(), `refused: project acme/widgets: job kind w-test writes the log store at "elsewhere", not at its log_prefix "w"`) {
		t.Errorf("exit %d:\n%s", code, out.String())
	}
	write(t, config, strings.Replace(mustRead(t, config), "elsewhere", "w", 1))
	out.Reset()
	if code := (Checker{Build: build, Out: &out}).Check(context.Background(), []File{f}); code != 0 || !strings.Contains(out.String(), "  schedule nightly: last never; every 1 days, next due 2026-12-19") {
		t.Errorf("exit %d:\n%s", code, out.String())
	}
}

// A project's notes are printed under it, and the check still passes.
func TestCheckPrintsAProjectsNotesAndPasses(t *testing.T) {
	r := newRig(t)
	f := files(t, map[string]string{"a": projectToml("acme/widgets", "w")})[0]
	build := func(context.Context, Host, Entry) (Wiring, error) {
		return Wiring{Loop: r.loop, Notes: []string{"no audit lands"}}, nil
	}
	var out bytes.Buffer
	if code := (Checker{Build: build, Out: &out}).Check(context.Background(), []File{f}); code != 0 || !strings.Contains(out.String(), "\n  note: no audit lands\n") {
		t.Errorf("exit %d:\n%s", code, out.String())
	}
}

func TestAScheduleTaskIsOptionalAndOnlyTheSuiteTaskIsKnownOncePerProject(t *testing.T) {
	project := projectToml("acme/widgets", "w")
	for name, c := range map[string]struct{ text, want string }{
		"unknown task":  {scheduleToml("nightly", "w-nightly", "1") + "task = \"mystery\"\n", `task "mystery"`},
		"suite twice":   {scheduleToml("a", "w-a", "1") + "task = \"suite\"\n" + scheduleToml("b", "w-b", "1") + "task = \"suite\"\n", "the suite task is used twice"},
		"audit twice":   {scheduleToml("a", "w-a", "1") + "task = \"map-caretaker\"\n" + scheduleToml("b", "w-b", "1") + "task = \"map-caretaker\"\n", "the map-caretaker task is used twice"},
		"check twice":   {scheduleToml("a", "w-a", "1") + "task = \"check:watch\"\n" + scheduleToml("b", "w-b", "1") + "task = \"check:watch\"\n", "the task check:watch is used twice"},
		"check no name": {scheduleToml("a", "w-a", "1") + "task = \"check:Bad Name\"\n", `task "check:Bad Name"`},
	} {
		path := filepath.Join(t.TempDir(), "d.toml")
		write(t, path, "dir = \"/srv/d\"\n"+goodJobs+logStore+project+c.text)
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to say %q", name, err, c.want)
		}
	}
	path := filepath.Join(t.TempDir(), "d.toml")
	write(t, path, "dir = \"/srv/d\"\n"+goodJobs+logStore+project+scheduleToml("full", "w-full", "1")+"task = \"suite\"\n"+scheduleToml("plain", "w-plain", "1")+scheduleToml("dl", "w-dl", "1")+"task = \"check:watch\"\n"+scheduleToml("map", "w-map", "1")+"task = \"map-caretaker\"\n")
	f, err := LoadFile(path)
	if err != nil || f.Host.Projects[0].Schedule[0].Task != TaskSuite || f.Host.Projects[0].Schedule[1].Task != "" || f.Host.Projects[0].Schedule[2].Task != "check:watch" || f.Host.Projects[0].Schedule[3].Task != TaskAudit {
		t.Fatalf("a sound file: %+v, %v", f, err)
	}
}

// A check named like a clone of the job folder would have that clone cleared when its folder is.
func TestTheJobClonesAreReservedNamesForChecks(t *testing.T) {
	for _, name := range []string{landing.SuiteCloneName, landing.CloneName} {
		if !slices.Contains(Reserved(), name) {
			t.Errorf("a check could be named %q", name)
		}
	}
}
