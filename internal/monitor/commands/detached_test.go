package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The test program stands in for the Monitor's own program and for the commands a button runs: given a mode word as its first argument it
// plays that part and exits, so one real child process (and the one it starts) runs on Linux, Windows and the Mac alike, with no cgo.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case DetachedCommand, StopStartCommand:
			os.Exit(Hidden(os.Args[1:], os.Stdout, settings.Env{}))
		case "beat": // beat FILE: writes the time to FILE until it is ended
			beat(os.Args[2])
		case "parent": // parent OWN CHILD: starts a program of its own that beats CHILD, waits for its first beat, then beats OWN
			child := exec.Command(os.Args[0], "beat", os.Args[3])
			if err := child.Start(); err != nil {
				os.Exit(4)
			}
			for { // OWN exists only once CHILD does, so OWN written means both programs run
				if _, err := os.Stat(os.Args[3]); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			beat(os.Args[2])
		case "identity": // identity: says the identity and file pointers it was started with
			fmt.Println("identity=" + os.Getenv("FOMO_IDENTITY"))
			fmt.Println("files=" + os.Getenv("SECRETS_FILES") + os.Getenv("SETTINGS_FILE"))
			os.Exit(0)
		case "waitfile": // waitfile FLAG: ends when FLAG exists
			for {
				if _, err := os.Stat(os.Args[2]); err == nil {
					os.Exit(0)
				}
				time.Sleep(20 * time.Millisecond)
			}
		case "ci-box": // the launcher's `ci-box stop --force`: says what DigitalOcean still holds (its first word after the program is the command)
			if strings.Join(os.Args[1:], " ") != "ci-box stop --box box.toml --force" {
				os.Exit(2)
			}
			fmt.Println("identity=" + os.Getenv("FOMO_IDENTITY"))
			fmt.Println("files=" + os.Getenv("SECRETS_FILES") + os.Getenv("SETTINGS_FILE"))
			fmt.Println("destroyed Droplet 4001")
			fmt.Fprintln(os.Stderr, "a warning on stderr")
			fmt.Println("left in DigitalOcean: 1 Droplets, 1 firewalls")
			os.Exit(0)
		case "starter": // starter LOG FLAG: starts a wrapped command as the window does, and ends at once, as a closing window does
			args := []string{DetachedCommand, "--timeout", "120", "--", os.Args[0], "waitfile", os.Args[3]}
			if err := Spawn(os.Args[0], args, os.TempDir(), os.Args[2], nil); err != nil {
				os.Exit(3)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// beat writes a temporary file and renames it over FILE, so a kill at any moment leaves FILE whole: os.WriteFile empties it first, and a
// kill between emptying and writing left it empty (the limit test failed about one run in ten).
func beat(file string) {
	for {
		if os.WriteFile(file+".tmp", []byte(time.Now().Format(time.RFC3339Nano)), 0o600) == nil {
			_ = os.Rename(file+".tmp", file)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, _ := os.ReadFile(path)
	return string(data)
}

// Claim 3: past its limit a command is gone with the program it started, and the log says so, with the pid before and the exit code after.
func TestACommandPastItsLimitIsEndedWithAProgramItStartedAndTheLogSaysSo(t *testing.T) {
	dir := t.TempDir()
	log, own, child := filepath.Join(dir, "log"), filepath.Join(dir, "own"), filepath.Join(dir, "child")
	out, err := os.Create(log)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	// A fresh run of the test binary can start slowly (a first start on a Windows runner); that start must not count against the limit, which is
	// the claim's own 4 seconds, so the binary is started once before the timed run.
	if b, err := exec.Command(os.Args[0], "identity").CombinedOutput(); err != nil {
		t.Fatalf("warm-up start failed: %v %s", err, b)
	}
	code := Detached{Out: out, Timeout: 4 * time.Second, Command: []string{os.Args[0], "parent", own, child}, Stop: make(chan os.Signal)}.Run()
	if code != 1 {
		t.Errorf("exit code %d, want 1 (ended at its limit)", code)
	}
	text := read(t, log)
	if !strings.HasPrefix(text, "# pid "+strconv.Itoa(os.Getpid())+"\n") || !strings.Contains(text, "Ended after 4 seconds: "+os.Args[0]+" took too long.") ||
		!strings.HasSuffix(text, "# exit 1\n") {
		t.Errorf("the log says %q", text)
	}
	before := [2]string{read(t, own), read(t, child)}
	if before[0] == "" || before[1] == "" {
		t.Fatalf("the command and the program it started were not both running before the limit: %q", before)
	}
	time.Sleep(300 * time.Millisecond) // a program left running would have beaten fifteen times by now
	if after := [2]string{read(t, own), read(t, child)}; after != before {
		t.Errorf("a program is still running after the limit: %q then %q", before, after)
	}
}

// Claim 4: a command outlives the process that started it, its log tells the next window that it runs, then how it ended.
func TestACommandStartedByTheWindowOutlivesItAndItsLogSaysSoThenHowItEnded(t *testing.T) {
	dir := t.TempDir()
	log, flag := filepath.Join(dir, "20261204-101500-123.log"), filepath.Join(dir, "end")
	if err := os.WriteFile(log, []byte(`# {"action": "stop:droplet", "title": "Stop"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(os.Args[0], "starter", log, flag).CombinedOutput(); err != nil { // it has exited when this returns
		t.Fatalf("the starting process failed: %v %s", err, out)
	}
	state := func() sources.Activity {
		a, err := sources.ParseLog(read(t, log), sources.PidAlive, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	until := func(done func(sources.Activity) bool, what string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if done(state()) {
				return
			}
		}
		t.Fatalf("the log never read %s: %q", what, read(t, log))
	}
	until(func(a sources.Activity) bool { return a.Running && a.Pid != nil }, "running")
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until(func(a sources.Activity) bool { return !a.Running && a.ExitCode != nil && *a.ExitCode == 0 }, "ended well")
}

// The identity reaches the command through Spawn and the hidden wrapper, whatever the Monitor's own environment holds; with none, the command
// gets the Monitor's environment as it is, and a button of the Droplet's gets it without the identity and the file pointers.
func TestTheIdentityReachesTheCommandThroughSpawnAndTheWrapper(t *testing.T) {
	t.Setenv("FOMO_IDENTITY", "monitor-own")
	t.Setenv("SECRETS_FILES", "monitor-secrets")
	t.Setenv("SETTINGS_FILE", "monitor-settings")
	says := []string{"identity"}
	stopStart := []string{StopStartCommand, "--logs", t.TempDir(), "--launcher", os.Args[0], "--box", "box.toml"}
	for name, c := range map[string]struct {
		identity, box, want, exit string
		args                      []string
	}{
		"with an identity": {"agent-one", "", "identity=agent-one\n", "0", says},
		"with none":        {"", "", "identity=monitor-own\nfiles=monitor-secretsmonitor-settings\n", "0", says},
		"of the Droplet's": {"", "linux", "identity=\nfiles=\n", "0", says},
		// The stop inside stop-start inherits the wrapper's environment; the stand-in leaves a Droplet, which is exit 3.
		"of the inner stop": {"", "linux", "identity=\nfiles=\n", "3", stopStart},
	} {
		log := filepath.Join(t.TempDir(), "log")
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := Command{Program: os.Args[0], Args: c.args, Limit: time.Minute, Identity: c.identity, BoxSystem: c.box}
		program, args := cmd.Wrapped(os.Args[0])
		if err := Spawn(program, args, os.TempDir(), log, cmd.Environ()); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for !strings.Contains(read(t, log), "# exit") && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if got := read(t, log); !strings.Contains(got, c.want) || !strings.Contains(got, "# exit "+c.exit) {
			t.Errorf("%s: the log says %q, want %q", name, got, c.want)
		}
	}
}
