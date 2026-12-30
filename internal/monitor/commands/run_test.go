package commands

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

type run struct {
	program, dir, log string
	args              []string
	env               []string
}

// fake runs nothing: it records the command line a press would have started.
func fake(t *testing.T, offered map[string]words.Action) (*Controls, *[]run, *[]string) {
	var started []run
	var woken []string
	r := sample("linux")
	return &Controls{
		Offered: func() map[string]words.Action { return offered },
		Refusal: func(id string) string { return "Can't " + id },
		Command: r.Command, Logs: filepath.Join(t.TempDir(), "logs"), Exe: r.Exe,
		Spawn: func(program string, args []string, dir, log string, env []string) error {
			started = append(started, run{program, dir, log, args, env})
			return nil
		},
		Wake: func(name string) { woken = append(woken, name) },
		Now:  func() time.Time { return time.Date(2026, 12, 4, 10, 15, 0, 123e6, time.Local) },
	}, &started, &woken
}

// Claim 2: a press runs only what is offered now, detached, with its log and the limit; the activity source is asked again at once.
func TestAPressRunsOnlyWhatIsOfferedNowDetachedWithItsLogAndItsTimeLimit(t *testing.T) {
	c, started, woken := fake(t, map[string]words.Action{"stop:droplet": {ID: "stop:droplet", Label: "Stop"}})
	if got := c.Run("remove:runpod:p"); got != "Can't remove:runpod:p" || len(*started) != 0 {
		t.Errorf("a button not offered ran: %q %v", got, *started)
	}
	if got := c.Run("deploy:v1.4.0"); got != "Can't deploy:v1.4.0" || len(*started) != 0 {
		t.Errorf("a button with no command ran: %q %v", got, *started)
	}
	if entries, _ := os.ReadDir(c.Logs); len(entries) != 0 {
		t.Errorf("a refused press left a log: %v", entries)
	}
	if got := c.Run("stop:droplet"); got != "" || len(*started) != 1 {
		t.Fatalf("an offered press: %q %v", got, *started)
	}
	r := (*started)[0]
	if want := []string{"detached", "--timeout", "5400", "--", launcherOf("ops"), "ci-box", "stop", "--box", sample("linux").BoxFile, "--wait"}; r.program != c.Exe ||
		r.dir != filepath.Join(string(filepath.Separator), "work", "ops") || !reflect.DeepEqual(r.args, want) {
		t.Errorf("started %+v, want %v", r, want)
	}
	head, _ := os.ReadFile(r.log)
	if want := `# {"action": "stop:droplet", "title": "Stop"}` + "\n"; string(head) != want {
		t.Errorf("the log starts %q, want %q", head, want)
	}
	if !reflect.DeepEqual(*woken, []string{"activity"}) {
		t.Errorf("the activity source is asked again at once: %v", *woken)
	}
}

func TestACommandLogIsTheSamplesFormatNamedByItsStartAndOnlyTheNewestAreKept(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 25; i++ {
		old := filepath.Join(dir, "20260101-0000"+string(rune('0'+i/10))+string(rune('0'+i%10))+"-000.log")
		_ = os.WriteFile(old, nil, 0o600)
		_ = os.Chtimes(old, time.Unix(0, 0), time.Unix(0, 0))
	}
	_ = os.WriteFile(filepath.Join(dir, "monitor.log"), []byte("kept"), 0o600)
	path, err := NewLog(dir, "stop:droplet", "Stop", time.Unix(1796377500, 123e6))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{8}-\d{6}-123\.log$`).MatchString(filepath.Base(path)) {
		t.Errorf("name %s", filepath.Base(path))
	}
	head, _ := os.ReadFile(path)
	if want := strings.SplitN(formats.Sample(t, "commands/20261204-101500-123.log"), "\n", 2)[0] + "\n"; string(head) != want {
		t.Errorf("the log starts %q, the shared sample %q", head, want)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "[0-9]*.log"))
	if _, err := os.Stat(filepath.Join(dir, "monitor.log")); len(logs) != keepLogs || err != nil {
		t.Errorf("kept %d command logs (want %d) and monitor.log %v", len(logs), keepLogs, err)
	}
}

func TestAPressDecidesOnTheLogsReadAgainUnderTheLockAndTwoPressesStartOneCommand(t *testing.T) {
	c, started, _ := fake(t, map[string]words.Action{"start:droplet": {ID: "start:droplet", Label: "Start"}})
	offered := c.Offered
	reread := 0
	c.Reread = func() { reread++ }
	c.Offered = func() map[string]words.Action {
		if reread == 0 {
			t.Error("the decision was made before the logs were read again")
		}
		if reread == 5 { // a command started since the last press (each press reads the logs before its decision and again once it started)
			return nil
		}
		return offered()
	}
	if got := c.Run("start:droplet"); got != "" || len(*started) != 1 {
		t.Fatalf("an offered press: %q %v", got, *started)
	}
	if got := c.Run("start:droplet"); got != "" || len(*started) != 2 {
		t.Fatalf("a second press: %q %v", got, *started)
	}
	if got := c.Run("start:droplet"); got != "Can't start:droplet" || len(*started) != 2 {
		t.Errorf("a press the reread logs no longer allow ran: %q %v", got, *started)
	}
}

func TestTwoPressesAtOnceStartOneCommandAndTheSecondIsRefused(t *testing.T) {
	c, _, _ := fake(t, map[string]words.Action{"start:droplet": {ID: "start:droplet", Label: "Start"}})
	startedNow, release := make(chan struct{}), make(chan struct{})
	spawned := 0
	running := false
	c.Reread = func() {} // the log of the started command shows it running at the next reread
	offered := c.Offered
	c.Offered = func() map[string]words.Action {
		if running {
			return nil
		}
		return offered()
	}
	c.Spawn = func(string, []string, string, string, []string) error {
		spawned++
		if c.mu.TryLock() { // the press holds the lock from the decision to the start: that is what refuses the second one
			c.mu.Unlock()
			t.Error("a press spawns without holding the controls' lock")
		}
		close(startedNow)
		<-release
		running = true
		return nil
	}
	first := make(chan string)
	go func() { first <- c.Run("start:droplet") }()
	<-startedNow
	second := make(chan string)
	go func() { second <- c.Run("start:droplet") }()
	close(release)
	if a, b := <-first, <-second; a != "" || b != "Can't start:droplet" || spawned != 1 {
		t.Errorf("first %q, second %q, %d spawned", a, b, spawned)
	}
}

func TestAPlainDropRunsNoForceAndForceRunsOnlyWhenItsOwnButtonIsOffered(t *testing.T) {
	plain, force := "drop:acme-dev-ab12", "drop_force:acme-dev-ab12"
	c, started, _ := fake(t, map[string]words.Action{plain: {ID: plain, Label: "Drop…"}})
	if got := c.Run(force); got != "Can't "+force || len(*started) != 0 {
		t.Fatalf("force ran with only the plain drop offered: %q %v", got, *started)
	}
	if got := c.Run(plain); got != "" || len(*started) != 1 || strings.Contains(strings.Join((*started)[0].args, " "), "--force") {
		t.Fatalf("the plain drop: %q %v", got, *started)
	}
	c, started, _ = fake(t, map[string]words.Action{force: {ID: force, Label: "Drop…"}})
	if got := c.Run(plain); got != "Can't "+plain || len(*started) != 0 {
		t.Fatalf("the plain drop ran with only force offered: %q %v", got, *started)
	}
	if got := c.Run(force); got != "" || len(*started) != 1 || !strings.HasSuffix(strings.Join((*started)[0].args, " "), "dev-pod drop --json --force acme-dev-ab12") {
		t.Errorf("force: %q %v", got, *started)
	}
}

// Claim 1: the unattended update starts only while it is still allowed after the command logs were read again, and then through the same
// wrapper and log as a button; the update buttons' command lines carry the window to swap and no secret.
func TestTheUnattendedUpdateStartsOnlyWhileAllowedAndRunsTheMonitorsOwnUpdate(t *testing.T) {
	c, started, _ := fake(t, nil)
	rereads := 0
	c.Reread = func() { rereads++ }
	c.Command = func(id string) (Command, error) {
		r := sample("linux")
		r.State, r.Window = "/state", 4242
		return r.Command(id)
	}
	if got := c.Automatic("update:auto", "Update the Factory", func() bool { return false }); got == "" || len(*started) != 0 || rereads != 1 {
		t.Fatalf("started while not allowed: %q %v (rereads %d)", got, *started, rereads)
	}
	if got := c.Automatic("update:auto", "Update the Factory", func() bool { return true }); got != "" || len(*started) != 1 {
		t.Fatalf("not started: %q %v", got, *started)
	}
	r := (*started)[0]
	args := strings.Join(r.args, " ")
	want := "detached --timeout 10800 -- " + sample("linux").Exe + " update --settings " + sample("linux").Settings + " --state /state --window 4242 --mode auto"
	if args != want {
		t.Errorf("command line\n got %q\nwant %q", args, want)
	}
}

// A press hands Spawn the environment of its button through Controls: a drop its project's identity or, with none, nothing of its own, and
// the Droplet's Stop an environment with no inherited identity.
func TestAPressHandsSpawnTheEnvironmentOfItsButton(t *testing.T) {
	t.Setenv("FOMO_IDENTITY", "monitor-own")
	offered := map[string]words.Action{}
	for _, id := range []string{"stop:droplet", "drop:acme-dev-1", "drop:bolt-dev-1"} {
		offered[id] = words.Action{ID: id, Label: "Press"}
	}
	c, started, _ := fake(t, offered)
	r := sample("linux")
	r.Identities = map[string]string{"acme": "agent-one"}
	c.Command = func(id string) (Command, error) {
		box := r
		if id == "drop:bolt-dev-1" { // here the Drop's project names no identity
			box.DropProject = "bolt"
		}
		return box.Command(id)
	}
	for _, id := range []string{"stop:droplet", "drop:acme-dev-1", "drop:bolt-dev-1"} {
		if got := c.Run(id); got != "" {
			t.Fatalf("%s: %q", id, got)
		}
	}
	if env := (*started)[0].env; env == nil || slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "FOMO_IDENTITY=") }) {
		t.Errorf("the Droplet's Stop was spawned with the Monitor's identity")
	}
	if env := (*started)[1].env; len(env) == 0 || env[len(env)-1] != "FOMO_IDENTITY=agent-one" {
		t.Errorf("the project with an identity was spawned with %d entries not ending in its identity", len(env))
	}
	if env := (*started)[2].env; env != nil {
		t.Errorf("the project with none was spawned with an environment of its own")
	}
}
