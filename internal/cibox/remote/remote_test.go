package remote_test

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

type call struct {
	ip, command string
	stdin       []byte
}

type fake struct {
	calls []call
	res   remote.Result
	err   error
}

func (f *fake) Run(_ context.Context, ip, command string, stdin []byte, _ time.Duration) (remote.Result, error) {
	f.calls = append(f.calls, call{ip, command, stdin})
	return f.res, f.err
}

// A file goes to the box through ssh's input: the command that stores it holds its checksum, owner, mode and place and
// never a byte of its content; a write that found the file changed says so, and no other failure names the output.
func TestAFileIsPutThroughTheInputAndNeverInTheCommand(t *testing.T) {
	r := &fake{}
	since := privatefile.Absent
	content := []byte("API_KEY=sentinel-secret-value\n")
	if err := remote.Put(context.Background(), r, "100.1.2.3", "/srv/box/it's.env", content, "ci", "ci", 0o600, &since); err != nil {
		t.Fatal(err)
	}
	got := r.calls[0]
	if string(got.stdin) != string(content) {
		t.Errorf("the input is %q", got.stdin)
	}
	for _, want := range []string{"umask 077", `'/srv/box/it'"'"'s.env'`, "chown ci:ci", "chmod 600", "sha256sum -c --status", "exit 3"} {
		if !strings.Contains(got.command, want) {
			t.Errorf("the command lacks %q: %s", want, got.command)
		}
	}
	if strings.Contains(got.command, "sentinel") {
		t.Errorf("the command holds the content: %s", got.command)
	}

	r.res = remote.Result{Code: remote.ChangedExit, Output: "sentinel-output"}
	if err := remote.Put(context.Background(), r, "100.1.2.3", "/srv/box/a.env", content, "ci", "ci", 0o600, &since); !errors.Is(err, remote.ErrChanged) {
		t.Errorf("a changed file is %v", err)
	}
	if err := remote.Put(context.Background(), r, "100.1.2.3", "/srv/box/a.env", content, "ci", "ci", 0o600, nil); err == nil || errors.Is(err, remote.ErrChanged) || strings.Contains(err.Error(), "sentinel") {
		t.Errorf("exit 3 with no check asked for is a failure that names no output: %v", err)
	}
	r.err = errors.New("ssh did not finish within 5m0s")
	if err := remote.Put(context.Background(), r, "100.1.2.3", "/srv/box/a.env", content, "ci", "ci", 0o600, nil); err == nil || strings.Contains(err.Error(), "sentinel") {
		t.Errorf("a call that did not finish is %v", err)
	}
}

// The ssh program is run with the command as one argument and the content on its input; its exit status comes back as a
// result with its output, and a program that cannot run is an error that shows no output.
func TestTheSshProgramGetsTheCommandAsOneArgumentAndTheContentOnItsInput(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CIBOX_FAKE_SSH", "1")
	s := remote.SSH{Program: self, KnownHosts: "known"}
	res, err := s.Run(context.Background(), "100.1.2.3", "cat /x", []byte("sentinel-secret\nline two\n"), 30*time.Second)
	if err != nil || res.Code != 7 {
		t.Fatalf("result %+v, %v", res, err)
	}
	if !strings.Contains(res.Output, "input:sentinel-secret\nline two\n") || !strings.Contains(res.Output, "args:root@100.1.2.3|cat /x\n") {
		t.Errorf("output %q", res.Output)
	}
	if strings.Contains(strings.SplitN(res.Output, "args:", 2)[1], "sentinel") {
		t.Errorf("the arguments hold the content: %q", res.Output)
	}
	if got := strings.Join(s.Args("100.1.2.3", "cat /x"), " "); !strings.Contains(got, "UserKnownHostsFile=known") || !strings.Contains(got, "BatchMode=yes") {
		t.Errorf("arguments %q", got)
	}
	if got := (remote.SSH{KnownHosts: "a b/known"}).Args("100.1.2.3", "true"); got[3] != `UserKnownHostsFile="a b/known"` {
		t.Errorf("a path with a space: %q", got)
	}
	if _, err := (remote.SSH{Program: "/no/such/ssh"}).Run(context.Background(), "100.1.2.3", "true", nil, time.Second); err == nil || strings.Contains(err.Error(), "/no/such") {
		t.Errorf("a program that cannot run is %v", err)
	}
}

// TestMain makes the test binary stand in for ssh when asked: it echoes its input and its last two arguments, and ends 7.
func TestMain(m *testing.M) {
	if os.Getenv("CIBOX_FAKE_SSH") == "1" {
		data, _ := io.ReadAll(os.Stdin)
		os.Stdout.WriteString("input:" + string(data) + "args:" + strings.Join(os.Args[len(os.Args)-2:], "|") + "\n")
		os.Exit(7)
	}
	os.Exit(m.Run())
}
