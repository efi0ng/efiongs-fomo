package stop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// A central Droplet's landing runs on a product box, so its stop reads each product's note: a test in flight is a
// landing, one that waits for the box is none.
func TestACentralStopReadsEachProductsLandingNote(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the question is a shell command")
	}
	box := boxtest.Central(t)
	box.Folders.Home = t.TempDir()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pgrep"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil { // no landing process here
		t.Fatal(err)
	}
	note := filepath.Join(box.ProductFolders(box.Central.Products[0]).Queue, "landing.json")
	if err := os.MkdirAll(filepath.Dir(note), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text string
		want landing
	}{{"", landingIdle}, {`{"job":"j","pr":7}`, landingRunning}, {`{"job":"j","pr":7,"retry_at":"2026-12-19T10:00:00+00:00"}`, landingIdle}} {
		if c.text != "" {
			if err := os.WriteFile(note, []byte(c.text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", "-c", landingCommand(box))
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, _ := cmd.Output()
		if got := readLanding(cmd.ProcessState.ExitCode(), string(out)); got != c.want {
			t.Errorf("note %q: %v, want %v (%q)", c.text, got, c.want, out)
		}
	}
}

// The box's answer to "is a landing running": a pull request under test, the daemon's note, a line that cannot be read are a landing; a suite or a pod
// job alone, or nothing, is not; anything but pgrep's 0 and 1 is not an answer.
func TestReadLanding(t *testing.T) {
	for _, c := range []struct {
		name   string
		code   int
		output string
		want   landing
	}{
		{"nothing runs", 1, "", landingIdle},
		{"a pull request under test", 0, "812 /usr/local/bin/landing test --dir /srv/box\n", landingRunning},
		{"only a suite job", 0, "812 /usr/local/bin/landing suite --dir /srv/box\n", landingIdle},
		{"a suite and a pull request", 0, "812 landing suite\n813 landing test\n", landingRunning},
		{"a pod job only", 0, "9 landing pod --x\n", landingIdle},
		{"the daemon's note", 1, "LANDING-NOTE-PRESENT\n", landingRunning},
		{"a match it cannot read", 0, "garbage\n", landingRunning},
		{"ssh failed", 255, "", landingUnknown},
	} {
		if got := readLanding(c.code, c.output); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
