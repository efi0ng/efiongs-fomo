package local

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/startproc"
)

// launchersLeft makes the test binary, run as a child, play a launcher that starts the next program as the Factory's
// do (startproc), so many times; the last one is the harness: it says its process id and lives until its input ends.
const launchersLeft = "NEEDS_YOU_LAUNCHERS_LEFT"

func init() {
	left, err := strconv.Atoi(os.Getenv(launchersLeft))
	if err != nil {
		return
	}
	if left > 0 {
		os.Setenv(launchersLeft, strconv.Itoa(left-1))
		code, err := startproc.Start(os.Args[0], nil, os.Environ())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
		os.Exit(code)
	}
	fmt.Println(os.Getpid())
	bufio.NewReader(os.Stdin).ReadString('\n')
	os.Exit(0)
}

// launch starts a harness below so many launchers and returns the process id of the first program, which is the one hc
// names as the terminal's foreground, and the harness's own.
func launch(t *testing.T, launchers int) (foreground, harness int) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), fmt.Sprint(launchersLeft, "=", launchers))
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); cmd.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if harness, err = strconv.Atoi(strings.TrimSpace(line)); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid, harness
}

// A Claude Code terminal's question is listed and its answer typed there, whether `claude` was started plainly or
// through the launcher, which on Windows stays in the foreground two processes above it (`fomo`, then `fomo-agents`).
func TestAQuestionIsListedHoweverClaudeCodeWasStarted(t *testing.T) {
	for name, launchers := range map[string]int{"plain": 0, "through the launcher": 2} {
		t.Run(name, func(t *testing.T) {
			foreground, harness := launch(t, launchers)
			r := newRig(t)
			r.claude.session(harness, "s1")
			r.claude.say("s1", format("Ship it"))
			r.hc.set(Terminal{Address: "t1", Agent: "claude-code", Cwd: "/work", PID: foreground, Status: "done", StatusAt: t0})
			if got := titlesOf(r.run()); got != "Ship it" {
				t.Fatalf("listed %q, want the question", got)
			}
			r.bus.answer("a1", "s1", "Ship it", "Yes")
			r.run()
			if len(r.hc.sent) != 1 || !strings.HasPrefix(r.hc.sent[0], "t1: ") {
				t.Fatalf("typed %q, want the answer in t1", r.hc.sent)
			}
		})
	}
}

// A launcher whose harness has written no record yet is an unreadable record, named by the foreground process.
func TestALauncherWithNoRecordBelowItIsUnreadable(t *testing.T) {
	foreground, _ := launch(t, 2)
	dir := t.TempDir()
	_, err := Claude{Dir: dir}.Read(context.Background(), Terminal{PID: foreground}, nil)
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), filepath.Join(dir, "sessions", fmt.Sprint(foreground)+".json")) {
		t.Fatalf("error %v, want the foreground process's missing record", err)
	}
}
