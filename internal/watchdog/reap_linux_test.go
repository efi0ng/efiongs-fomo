package watchdog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// reaperEnv, when set, makes TestReaperHelper the container's first process in small: a child subreaper (every orphan
// below it becomes its child, as on a pod's PID 1) that execs bash with the script the variable holds.
const reaperEnv = "WATCHDOG_REAPER_SCRIPT"

func TestReaperHelper(t *testing.T) {
	script := os.Getenv(reaperEnv)
	if script == "" {
		t.Skip("run only as the reaper of TestStartScriptReapsOrphans")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		os.Exit(3)
	}
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		os.Exit(4)
	}
	_ = syscall.Exec(bash, []string{"bash", "-c", script}, os.Environ()) // the subreaper flag survives exec
	os.Exit(5)
}

// Claim: when the start script's ending is the first process, an orphan that has ended is gone from /proc within a
// second, as FOMO-189 asks; with the former `exec sleep infinity` it stays a zombie and this test fails. The ending runs
// under bash (as the providers run Boot) in a subreaper, after a shell that leaves a short sleep behind.
func TestStartScriptReapsOrphans(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed here, so the start script was not run")
	}
	pidFile := filepath.Join(t.TempDir(), "orphan")
	script := `sh -c 'sleep 0.3 & echo $! >"$0"' "` + pidFile + `"` + "\n" + stayUp
	cmd := exec.Command(os.Args[0], "-test.run=^TestReaperHelper$")
	cmd.Env = append(os.Environ(), reaperEnv+"="+script)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the orphan's pid was never written")
		}
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	stat := "/proc/" + strconv.Itoa(pid) + "/stat"
	// The orphan ends 0.3 s after it starts; give it that and the second the issue allows.
	deadline := time.Now().Add(1300 * time.Millisecond)
	for {
		b, err := os.ReadFile(stat)
		if err != nil {
			return // reaped
		}
		if time.Now().After(deadline) {
			t.Fatalf("the orphan %d is still in /proc 1 s after it ended: %s", pid, b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
