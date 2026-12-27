package setup_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// withAudit lists the audit's job, its schedule and its table, and gives the box a pinned map-caretaker.
func (w *world) withAudit() {
	w.box.Jobs = append(w.box.Jobs, cibox.Job{Name: "map-caretaker", Kind: cibox.JobMapCaretaker, TimeLimitSeconds: 5000})
	w.box.Sweeps = append(w.box.Sweeps, cibox.Sweep{Name: "map-caretaker", Setting: "SWEEP_MAP_CARETAKER_DAYS", Job: "map-caretaker", Task: daemon.TaskAudit})
	w.box.Secrets.CaretakerKeyFile = "CARETAKER_KEY_FILE"
	w.box.MapCaretaker = &cibox.MapCaretaker{Settings: "tools/audit.toml", Session: "tools/audit-session.toml", ClientIDSecret: "CARETAKER_CLIENT_ID",
		PodCapSetting: "AUDIT_POD_CAP", ModelCapSetting: "AUDIT_MODEL_CAP"}
	w.fetch.Programs["map-caretaker"] = []byte("map-caretaker v1")
	w.fetch.Programs["map-check"] = []byte("map-check v1")
}

// A box file with the audit's job and schedule gives the job service a kind that takes only a run id and a card and runs the audit with names and paths
// (never a key), and the daemon a schedule for it, which its own reader accepts; a box file without them gives the files it always did.
func TestTheAuditsJobAndScheduleGiveTheExpectedJobAndDaemonFilesAndNothingElseChanges(t *testing.T) {
	plain := newWorld(t)
	plain.inUse()
	plain.withDaemon()
	if err := plain.run(master); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{oneBoxJobConfig, oneBoxDaemonFile} {
		if text := plain.host.Text(path); strings.Contains(text, "map-caretaker") || strings.Contains(text, "args_match") {
			t.Errorf("%s names the audit with no audit listed:\n%s", path, text)
		}
	}
	for _, name := range []string{"map-caretaker", "map-check"} {
		if slices.Contains(plain.fetch.Asked, name) || plain.host.Files["/usr/local/bin/"+name] != nil {
			t.Errorf("a box with no audit job installed %s", name)
		}
	}

	w := newWorld(t)
	w.inUse()
	w.withDaemon()
	w.withAudit()
	if err := w.run(master); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, text string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	cfg, err := jobs.LoadConfig(write("jobs.toml", w.host.Text(oneBoxJobConfig)))
	if err != nil {
		t.Fatalf("the job service refuses its file: %v\n%s", err, w.host.Text(oneBoxJobConfig))
	}
	kind := cfg.Kinds["map-caretaker"]
	want := "/usr/local/bin/map-caretaker run --dir /srv/box --target master --repo git@example.test:acme/project.git --settings tools/audit.toml --session tools/audit-session.toml " +
		"--secrets /srv/box/secrets.env --client-id-secret CARETAKER_CLIENT_ID --key-file-secret CARETAKER_KEY_FILE --review /usr/local/bin/review " +
		"--pool-login /srv/box/.config/example-ci --deploy-key-file /srv/box/.ssh/deploy --release-from /srv/box/project --pod-cap-env AUDIT_POD_CAP --model-cap-env AUDIT_MODEL_CAP"
	if got := strings.Join(kind.Command, " "); got != want || kind.TimeLimitSeconds != 5000 || len(cfg.Kinds) != 5 {
		t.Errorf("the audit's kind is %q (limit %d), want %q", got, kind.TimeLimitSeconds, want)
	}
	for _, args := range [][]string{{"20261221-030000", "docs.md"}, {"20261221-030000", "a-b_c.1.md"}, {"20261221-030000", "docs.md", "1287"}} {
		if bad, ok := jobsAllow(kind, args); !ok {
			t.Errorf("the job service turns away %v at %q", args, bad)
		}
	}
	for _, args := range [][]string{{"--settings"}, {"../x.md"}, {"20261221-030000", "a.md; rm"}, {"2026-12-21"}, {"20261221-030000", "docs.md", "12a"}, {"20261221-030000", "docs.md", "-1"}} {
		if _, ok := jobsAllow(kind, args); ok {
			t.Errorf("the job service takes %v", args)
		}
	}
	f, err := daemon.LoadFile(write("example.toml", w.host.Text(oneBoxDaemonFile)))
	if err != nil {
		t.Fatalf("the daemon refuses its file: %v", err)
	}
	var schedule []daemon.Schedule
	for _, s := range f.Host.Projects[0].Schedule {
		if s.Task == daemon.TaskAudit {
			schedule = append(schedule, s)
		}
	}
	if len(schedule) != 1 || schedule[0].Name != "map-caretaker" || schedule[0].Kind != "map-caretaker" || schedule[0].Days != 1 {
		t.Errorf("the audit's schedule is %+v", schedule)
	}
	if got := string(w.host.Files["/usr/local/bin/map-caretaker"].Data); got != "map-caretaker v1" {
		t.Errorf("the pinned map-caretaker on the box is %q", got)
	}
	if got := string(w.host.Files["/usr/local/bin/map-check"].Data); got != "map-check v1" {
		t.Errorf("the pinned map-check on the box is %q: the daemon's next call runs it by name", got)
	}
}

// jobsAllow is whether every argument matches, as a whole, one of the kind's patterns (the job service's own rule), and the first that does not.
func jobsAllow(k jobs.Kind, args []string) (string, bool) {
	for _, a := range args {
		ok := false
		for _, p := range k.ArgsMatch {
			ok = ok || regexp.MustCompile(`\A(?:`+p+`)\z`).MatchString(a)
		}
		if !ok {
			return a, false
		}
	}
	return "", true
}

// A box file that lists the audit's job has the pinned audit program, or the set-up fails before the job file is written: the job would name a program the box lacks.
func TestABoxListingTheAuditsJobFailsWithoutThePinnedProgram(t *testing.T) {
	w := centralWorld(t, centralText()) // its first product has a map caretaker
	w.started(t)
	delete(w.fetch.Programs, "map-caretaker")
	err := w.run(setup.Options{})
	if err == nil || !strings.Contains(err.Error(), "map-caretaker") {
		t.Fatalf("the set-up went on without the audit program: %v", err)
	}
	if text := w.host.Text(jobConfig); strings.Contains(text, "map-caretaker") {
		t.Errorf("the job file names the audit though its program is missing:\n%s", text)
	}
}
