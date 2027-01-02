package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
)

// The printed line, pasted into a shell, logs in with the system's own ssh when the known-hosts path has a space (a Mac's
// settings folder is in "Application Support"), and a host key other than the pinned one is refused.
func TestThePrintedLineLogsInFromAFolderWithASpaceAndRefusesAnotherHostKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the line is run by sh")
	}
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh is not installed here")
	}
	private, public := sshtest.NewKey(t)
	server := sshtest.Start(t, public)
	server.Reply = func(string) (string, uint32, bool) { return "hello", 0, true }
	dir := filepath.Join(t.TempDir(), "Application Support")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, known := filepath.Join(dir, "key"), filepath.Join(dir, "dev_pod_known_hosts")
	if err := os.WriteFile(key, private, 0o600); err != nil {
		t.Fatal(err)
	}
	line := sshLine(key, devpod.Up{Address: server.Address, Port: server.Port, User: "agent", KnownHosts: known})
	login := func(hostKey string) (string, error) {
		t.Helper()
		if err := devpod.PinHostKey(known, server.Address, server.Port, hostKey); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("sh", "-c", line+" true").CombinedOutput()
		return string(out), err
	}
	if out, err := login(server.HostKey); err != nil || !strings.Contains(out, "hello") {
		t.Errorf("the pinned host key: %v: %s", err, out)
	}
	_, other := sshtest.NewKey(t)
	if out, err := login(other); err == nil || !strings.Contains(out, "Host key verification failed") {
		t.Errorf("another host key: %v: %s", err, out)
	}
}
