package queue

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestARepositoryWithNoQueueNeedsOnlyTheCaretakersFactsAndALandingProjectItsFullTables(t *testing.T) {
	small := "[plan]\nworktrees = \"../w\"\nbase = \"trunk\"\n[daemon]\nowner = \"o\"\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"a.toml\"\npriority = \"low\"\n"
	read := func(text string) (string, Facts, error) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := LoadCaretakerFacts(dir)
		return dir, f, err
	}
	dir, f, err := read(small)
	if err != nil || f.Target != "trunk" || f.Owner != "o" || f.Audit == nil || f.Audit.Settings != "a.toml" {
		t.Fatalf("%+v, %v", f, err)
	}
	if _, _, err := read(strings.Replace(small, "worktrees = \"../w\"\n", "", 1)); err != nil {
		t.Errorf("a [plan] table of the base alone: %v", err)
	}
	if _, err := LoadFacts(dir); err == nil || !strings.Contains(err.Error(), "[landing]") {
		t.Errorf("a landing project with no [landing]: %v", err)
	}
	if _, err := LoadDaemon(dir); err == nil || !strings.Contains(err.Error(), "[daemon] accept_label is missing") {
		t.Errorf("a landing project with no accept_label: %v", err)
	}
	for text, want := range map[string]string{
		strings.Replace(small, "owner = \"o\"\n", "", 1):               "[daemon] owner is missing",
		strings.Replace(small, "owner = \"o\"", "owners = \"o\"", 1):   "unknown key daemon.owners",
		strings.Replace(small, "priority = \"low\"\n", "", 1):          "priority is missing",
		strings.Replace(small, "base = \"trunk\"\n", "", 1):            "[plan] base is missing",
		strings.Replace(small, "[daemon]\nowner = \"o\"\n", "", 1)[:0]: "has no [plan] table",
	} {
		if _, _, err := read(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
	}
}
