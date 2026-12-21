//go:build !windows

package session_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// standIn is the reporter the launcher starts as `model-use`: it logs its start and arguments, ignores the signals the real one
// ignores, reads its input to the end, waits $D/last-delay seconds (a slow last report) and logs the final one.
const standIn = `#!/bin/sh
echo "reporter-start $*" >> "$D/log"
echo $$ > "$D/reporter-pid"
trap '' INT HUP TERM PIPE
cat > /dev/null
sleep "$(cat "$D/last-delay" 2>/dev/null || echo 0)"
echo reporter-final >> "$D/log"
`

// reportWorld is a target-style sh world whose launcher has a report folder, a token file and the stand-in reporter.
func reportWorld(t *testing.T) *shWorld {
	t.Helper()
	w := newShWorld(t, "")
	w.write(filepath.Join(w.d, "model-use"), standIn)
	w.write(filepath.Join(w.d, "token.json"), "token-secret")
	w.write(w.script, session.LauncherScript(session.LauncherSettings{Clone: filepath.ToSlash(w.clone), Place: session.PlaceTarget, ReportDir: filepath.ToSlash(filepath.Join(w.d, "rep")),
		ToolsDir: filepath.ToSlash(filepath.Join(w.d, "no-tools"))}))
	return w
}

func (w *shWorld) token() string { return filepath.ToSlash(filepath.Join(w.d, "token.json")) }

func (w *shWorld) has(name string) bool {
	_, err := os.Stat(filepath.Join(w.d, name))
	return err == nil
}

// runWith starts the launcher with extra arguments and returns its exit status and stderr.
func (w *shWorld) runWith(extraEnv []string, args ...string) (int, string) {
	cmd := exec.Command(w.sh, append([]string{filepath.ToSlash(w.script), "claude"}, args...)...)
	cmd.Env = append(w.env(), extraEnv...)
	var errs strings.Builder
	cmd.Stderr = &errs
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), errs.String()
	} else if err != nil {
		w.t.Fatal(err)
	}
	return 0, errs.String()
}

// alive is whether a process still runs (a zombie waiting for its parent does not).
func alive(pid int) bool {
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		return !strings.HasPrefix(string(data[strings.LastIndexByte(string(data), ')')+2:]), "Z")
	}
	return syscall.Kill(pid, 0) == nil
}

func (w *shWorld) pid(name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(w.read(name)))
	return n
}

func (w *shWorld) waitFor(what string, ok func() bool) {
	w.t.Helper()
	for i := 0; i < 150; i++ {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatalf("gave up waiting for %s; log %q", what, w.read("log"))
}

// Claims 2, 6 and 4 (the status): the reporter starts before session_before with the token file and the account's cache, the last
// report comes after session_after, the token file is gone, no reporter is left, and the harness's own exit status is kept.
func TestTheReporterRunsAroundTheSessionAndTheLastReportComesAfterSessionAfter(t *testing.T) {
	for _, status := range []int{0, 3} {
		w := reportWorld(t)
		w.write(filepath.Join(w.d, "harness"), "exit "+strconv.Itoa(status))
		w.write(filepath.Join(w.d, "last-delay"), "1")
		code, errs := w.runWith(nil, "--progress-token", w.token(), "--report")
		rep := filepath.ToSlash(filepath.Join(w.d, "rep"))
		want := "reporter-start report --token-file " + w.token() + " --cache " + rep + "/account-use.json\nsession_before\nplace=pod\nrun\nsession_after\nplace=pod\nreporter-final\n"
		if code != status || errs != "" || w.read("log") != strings.Replace(want, "place=pod", "place=target", 2) {
			t.Errorf("exit %d (want %d), stderr %q, log %q", code, status, errs, w.read("log"))
		}
		if w.has("token.json") || alive(w.pid("reporter-pid")) {
			t.Errorf("token file left: %v, reporter left: %v", w.has("token.json"), alive(w.pid("reporter-pid")))
		}
		if _, err := os.Stat(filepath.Join(w.d, "rep", "reporter.log")); err != nil {
			t.Errorf("no log file for the reporter's lines: %v", err)
		}
		if w.has("fd4") {
			t.Errorf("a child of the launcher held the reporter's input: %s", w.read("fd4"))
		}
	}
}

// Claim 1, for the Linux end (the launcher is killed, or stopped): the harness started a process that still runs, yet the
// reporter's input closes, so it finishes its slow last report and goes; after a kill no session_after runs and the token file stays;
// an interrupt runs session_after first and removes the token file.
func TestTheReporterFinishesItsLastReportWhenTheLauncherEndsWhileAProcessOfTheHarnessRuns(t *testing.T) {
	for _, how := range []string{"kill", "interrupt"} {
		t.Run(how, func(t *testing.T) {
			w := reportWorld(t)
			w.write(filepath.Join(w.d, "harness"), "sleep 300 & echo $! > \"$D/child-pid\"; echo $$ > \"$D/harness-pid\"; while :; do sleep 1; done")
			w.write(filepath.Join(w.d, "last-delay"), "2")
			cmd := exec.Command(w.sh, w.script, "claude", "--progress-token", w.token(), "--report")
			cmd.Env = w.env()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				for _, f := range []string{"child-pid", "harness-pid"} {
					if p := w.pid(f); p > 0 {
						syscall.Kill(p, syscall.SIGKILL)
					}
				}
			})
			w.waitFor("the harness", func() bool { return w.pid("child-pid") > 0 })
			if how == "kill" {
				cmd.Process.Kill()
			} else {
				cmd.Process.Signal(os.Interrupt)
			}
			cmd.Wait()
			if !alive(w.pid("child-pid")) {
				t.Fatal("the process the harness started is gone, so the test shows nothing")
			}
			if how == "kill" { // nobody waits for the reporter now: it ends alone
				w.waitFor("the last report", func() bool { return strings.Contains(w.read("log"), "reporter-final") })
			}
			w.waitFor("the reporter to end", func() bool { return !alive(w.pid("reporter-pid")) })
			log := w.read("log")
			if how == "kill" && (strings.Contains(log, "session_after") || !w.has("token.json")) {
				t.Errorf("after a kill: log %q, token file left %v", log, w.has("token.json"))
			}
			if how == "interrupt" && (!strings.HasSuffix(log, "session_after\nplace=target\nreporter-final\n") || w.has("token.json")) {
				t.Errorf("after an interrupt: log %q, token file left %v", log, w.has("token.json"))
			}
		})
	}
}

// Claim 3 (reported twice): a caller's own --progress-token without --report starts no reporter, and nor does a pod's launcher
// (no report folder) given --report; the token file is the caller's and stays.
func TestACallersOwnTokenAndAPodsLauncherStartNoReporter(t *testing.T) {
	w := reportWorld(t)
	if code, errs := w.runWith(nil, "--progress-token", w.token()); code != 0 || errs != "" || w.has("reporter-pid") || !w.has("token.json") {
		t.Errorf("a caller's own token: exit %d, %q, reporter started %v, token kept %v", code, errs, w.has("reporter-pid"), w.has("token.json"))
	}
	w.write(w.script, session.LauncherScript(session.LauncherSettings{Clone: filepath.ToSlash(w.clone), ToolsDir: filepath.ToSlash(filepath.Join(w.d, "no-tools"))}))
	if code, errs := w.runWith(nil, "--progress-token", w.token(), "--report"); code != 0 || errs != "" || w.has("reporter-pid") || !w.has("token.json") {
		t.Errorf("a pod's launcher: exit %d, %q, reporter started %v, token kept %v", code, errs, w.has("reporter-pid"), w.has("token.json"))
	}
}

// Claim 4: a reporter that hangs after its input closes holds the launcher for the wait only, then is ended; the harness's status
// is kept.
func TestAReporterThatHangsHoldsTheLauncherForItsLimitOnly(t *testing.T) {
	w := reportWorld(t)
	w.write(filepath.Join(w.d, "harness"), "exit 3")
	w.write(filepath.Join(w.d, "last-delay"), "120")
	began := time.Now()
	code, errs := w.runWith([]string{"FOMO_REPORTER_WAIT=2"}, "--progress-token", w.token(), "--report")
	took := time.Since(began)
	if code != 3 || errs != "" || took < 2*time.Second || took > 20*time.Second {
		t.Errorf("exit %d, %q, after %v", code, errs, took)
	}
	if alive(w.pid("reporter-pid")) || w.has("token.json") {
		t.Errorf("reporter left %v, token file left %v", alive(w.pid("reporter-pid")), w.has("token.json"))
	}
}

// Claim 5: with no model-use, or one that cannot start, one line says so and the session goes on.
func TestAReporterThatCannotStartIsOneLineAndTheSessionGoesOn(t *testing.T) {
	for name, missing := range map[string]bool{"missing": true, "fails": false} {
		t.Run(name, func(t *testing.T) {
			w := reportWorld(t)
			if missing {
				os.Remove(filepath.Join(w.d, "model-use"))
			} else {
				w.write(filepath.Join(w.d, "model-use"), "#!/bin/sh\nexit 1\n")
			}
			code, errs := w.runWith([]string{"PATH=" + w.d + ":/usr/bin:/bin"}, "--progress-token", w.token(), "--report")
			if code != 0 || strings.Count(errs, "\n") != 1 || !strings.Contains(errs, "this session's model use is not reported") || w.read("log") != "session_before\nplace=target\nrun\nsession_after\nplace=target\n" {
				t.Errorf("exit %d, stderr %q, log %q", code, errs, w.read("log"))
			}
			if w.has("token.json") {
				t.Error("the Factory's token file was left")
			}
		})
	}
}
