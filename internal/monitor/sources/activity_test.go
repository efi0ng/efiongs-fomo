package sources

import (
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
)

func TestTheCommandLogSamplesReadAsTheHandWrittenReadings(t *testing.T) {
	for name, want := range formats.Load(t).CommandLogs {
		got, err := ParseLog(formats.Sample(t, name), func(int) bool { return want.Alive }, time.Duration(want.AgeS*float64(time.Second)))
		if err != nil {
			t.Fatal(name, err)
		}
		same := got.Action == want.Action && got.Title == want.Title && got.Running == want.Running && got.LastLine == want.LastLine &&
			(got.ExitCode == nil) == (want.ExitCode == nil) && (got.Pid == nil) == (want.Pid == nil)
		if same && want.ExitCode != nil {
			same = *got.ExitCode == *want.ExitCode
		}
		if same && want.Pid != nil {
			same = *got.Pid == *want.Pid
		}
		if !same {
			t.Errorf("%s reads %+v, want %+v", name, got, want)
		}
	}
}

func TestEveryRunningCommandIsKnownAndTheLogIsAskedFasterWhileOneRuns(t *testing.T) {
	log := func(action, extra string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("# {\"action\": \"" + action + "\", \"title\": \"T\"}\n" + extra), ModTime: now.Add(-time.Minute)}
	}
	dir := fstest.MapFS{
		"20261204-100000-001.log": log("start:daemon", "# pid 11\nstarted\n# exit 0\n"),
		"20261204-100100-002.log": log("stop:droplet", "# pid 22\nStopping\n"),
		"20261204-100050-003.log": log("deploy:v1.4.0", "# pid 33\n"),
		"monitor.log":             log("not a command", ""),
	}
	a, err := ReadActivity([]LogDir{{dir}}, alive(22, 33), now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Action != "stop:droplet" || !a.Running || a.Previous == nil || a.Previous.Action != "deploy:v1.4.0" {
		t.Errorf("newest %+v", a)
	}
	if want := []string{"deploy:v1.4.0", "stop:droplet"}; !slices.Equal(a.RunningActions, want) {
		t.Errorf("running %v, want %v: a Stop's log must not hide a Deploy", a.RunningActions, want)
	}
	if a, err = ReadActivity([]LogDir{{fstest.MapFS{}}}, alive(), now); err != nil || a.Found {
		t.Errorf("no logs is no command, not can't tell: %+v %v", a, err)
	}
	if ActivityPace(Result{Value: Activity{Running: true}}) != 2*time.Second || ActivityPace(Result{Value: Activity{}}) != 15*time.Second {
		t.Error("the log is asked every 2 s while a command runs, else every 15")
	}
}

func TestACommandStartedHoursAgoRunsWhileItsWrapperLivesWhateverTheAge(t *testing.T) {
	old := now.Add(-2 * time.Hour)
	dir := fstest.MapFS{
		"20261204-080000-001.log": {Data: []byte("# {\"action\": \"start:droplet\", \"title\": \"T\"}\n# pid 9\nx\n"), ModTime: old},
		"20261204-080100-002.log": {Data: []byte("# {\"action\": \"stop:droplet\", \"title\": \"T\"}\n# pid 10\nfailed\n# exit 1\n"), ModTime: old},
	}
	for _, c := range []struct {
		alive func(int) bool
		want  []string
	}{{alive(9), []string{"start:droplet"}}, {alive(), nil}} {
		a, err := ReadActivity([]LogDir{{dir}}, c.alive, now)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(a.RunningActions, c.want) {
			t.Errorf("running %v, want %v for a two-hour-old log", a.RunningActions, c.want)
		}
	}
}

func TestOneUnreadableLogLosesOnlyItselfAndBlocksWhatConflictsWhileItMayRun(t *testing.T) {
	young := func(data string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(data), ModTime: now.Add(-time.Second)}
	}
	old := func(data string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(data), ModTime: now.Add(-time.Hour)}
	}
	dir := fstest.MapFS{
		"20261204-100000-001.log": old("# {\"action\": \"deploy:v1.4.0\"}\n# pid 33\n"),
		"20261204-100000-002.log": old("# {\"action\":"),                       // half written, and long dead
		"20261204-100000-003.log": young("# {\"action\": \"x\"}\n# pid abc\n"), // not understood, and young
	}
	a, err := ReadActivity([]LogDir{{dir}}, alive(33), now)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"deploy:v1.4.0", UnreadableID}; !slices.Equal(a.RunningActions, want) {
		t.Errorf("running %v, want %v: a bad log must not hide the live Deploy and a young one may run", a.RunningActions, want)
	}
	delete(dir, "20261204-100000-003.log")
	if a, _ = ReadActivity([]LogDir{{dir}}, alive(33), now); !slices.Equal(a.RunningActions, []string{"deploy:v1.4.0"}) || a.Action != "" {
		t.Errorf("an old unreadable log is skipped: %+v", a)
	}
}
