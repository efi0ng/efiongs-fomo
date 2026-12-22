//go:build windows || darwin

package logins

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary is also the stand-in claude: run with standInMode set, it acts as `claude setup-token` does in that mode.
const (
	standInMode = "LOGINS_STANDIN"
	standInPIDs = "LOGINS_STANDIN_PIDS" // a folder: each stand-in process writes a file named by its pid there
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(standInMode); mode != "" {
		standIn(mode)
		return
	}
	os.Exit(m.Run())
}

// standIn is the stand-in claude. token: prints a token and waits for input, as claude setup-token does. silent: prints
// nothing and never ends. child: starts an attached (silent) child on its terminal, prints a token and ends, leaving the child.
func standIn(mode string) {
	if mode != "attached" { // the child's pid is written by its parent, before the parent can be stopped
		_ = os.WriteFile(filepath.Join(os.Getenv(standInPIDs), strconv.Itoa(os.Getpid())), nil, 0o600)
	}
	switch mode {
	case "token":
		fmt.Print("Your OAuth token (valid for 1 year):\r\n\r\n" + newClaude + "\r\n\r\nStore this token securely.\r\n")
		waitForInput()
	case "silent", "attached":
		waitForInput()
	case "child":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), standInMode+"=attached")
		child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
		if child.Start() != nil {
			os.Exit(3)
		}
		_ = os.WriteFile(filepath.Join(os.Getenv(standInPIDs), strconv.Itoa(child.Process.Pid)), nil, 0o600)
		fmt.Print(newClaude + "\r\n")
	}
}

// waitForInput reads the terminal until it ends: nothing types on it, so that is when the stand-in is stopped.
func waitForInput() {
	buf := make([]byte, 64)
	for {
		if _, err := os.Stdin.Read(buf); err != nil {
			return
		}
	}
}

// signInWithStandIn runs a Claude sign-in on the platform's real runner with the stand-in in mode, and gives what it said, how long
// it took and the stand-in processes it started. Those left running are killed when the test ends.
func signInWithStandIn(t *testing.T, mode string, wait time.Duration) (string, time.Duration, []int, *Service) {
	t.Helper()
	pids := t.TempDir()
	t.Setenv(standInMode, mode)
	t.Setenv(standInPIDs, pids)
	s, _, _ := service(t, 500, "")
	storeClaude(t, s, oldClaude)
	s.ClaudeWait = wait
	s.RunClaude = func(ctx context.Context) ([]byte, error) { return runStandIn(ctx, os.Args[0]) }
	began := time.Now()
	said := s.signInClaude()
	took := time.Since(began)
	entries, _ := os.ReadDir(pids)
	var started []int
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil {
			started = append(started, pid)
		}
	}
	t.Cleanup(func() {
		for _, pid := range started {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	})
	return said, took, started, s
}

// A claude that prints its token and then waits gives a saved token within seconds, and is stopped.
func TestAClaudeThatPrintsItsTokenAndWaitsIsStoppedAndTheTokenSaved(t *testing.T) {
	said, took, started, s := signInWithStandIn(t, "token", time.Minute)
	if said != "" || claudeOn(t, s) != newClaude || took > 10*time.Second {
		t.Errorf("said %q after %v; the stored token is the new one: %v", said, took, claudeOn(t, s) == newClaude)
	}
	if len(started) != 1 || !processEnded(t, started[0]) {
		t.Errorf("the stand-in %v did not end", started)
	}
}

// A claude that prints nothing and never ends is stopped at the limit, with the warning, and keeps the old token.
func TestAClaudeThatPrintsNothingIsStoppedAtTheLimit(t *testing.T) {
	const wait = 2 * time.Second
	said, took, started, s := signInWithStandIn(t, "silent", wait)
	if !strings.Contains(said, "stopped") || claudeOn(t, s) != oldClaude || took < wait || took > wait+releaseWait+5*time.Second {
		t.Errorf("said %q after %v, want the warning after about %v", said, took, wait)
	}
	if len(started) != 1 || !processEnded(t, started[0]) {
		t.Errorf("the stand-in %v did not end", started)
	}
	if New(t.TempDir(), nil).ClaudeWait != time.Minute {
		t.Error("a Claude sign-in's limit is not 1 minute")
	}
}

// A process left attached to claude's terminal does not hold the sign-in past the release limit.
func TestAChildLeftOnClaudesTerminalDoesNotHoldTheSignIn(t *testing.T) {
	said, took, started, s := signInWithStandIn(t, "child", time.Minute)
	if said != "" || claudeOn(t, s) != newClaude || took > releaseWait+5*time.Second {
		t.Errorf("said %q after %v; the stored token is the new one: %v", said, took, claudeOn(t, s) == newClaude)
	}
	if len(started) != 2 {
		t.Errorf("the stand-in started %d processes, want claude and its child", len(started))
	}
}
