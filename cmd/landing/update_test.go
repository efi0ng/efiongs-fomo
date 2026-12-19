package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

func placed(t *testing.T, pkg string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".fomo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".fomo", "placed.json"), []byte(`{"package":"`+pkg+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func daemonOf(name string, checkouts ...string) daemon.File {
	f := daemon.File{Name: name}
	for i, c := range checkouts {
		f.Host.Projects = append(f.Host.Projects, daemon.Entry{Repo: "acme/p" + string(rune('1'+i)), Checkout: c})
	}
	return f
}

// Projects that share a daemon but pick different Factory releases: check names the one that needs its own daemon.
func TestCheckNamesTheProjectThatNeedsADaemonOfItsOwn(t *testing.T) {
	notes := releaseNotes([]daemon.File{
		daemonOf("a", placed(t, "v2.1.0"), placed(t, "v2.1.0"), placed(t, "v2.2.0")),
		daemonOf("b", placed(t, "v2.1.0"), placed(t, "v2.1.0")),
		daemonOf("c", placed(t, "v1.0.0")),
	})
	if len(notes) != 1 || !strings.Contains(notes[0], "acme/p3 picks Factory release v2.2.0") || !strings.HasSuffix(notes[0], "acme/p3 needs its own daemon") {
		t.Fatalf("notes %q", notes)
	}
}
