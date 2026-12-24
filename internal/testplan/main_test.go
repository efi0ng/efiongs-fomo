package main

import (
	"strings"
	"testing"
)

// The file's lines are read strictly (a loosened check must be a visible line), and a system leaves out only its own entries.
func TestParseAndPackages(t *testing.T) {
	entries, err := Parse(strings.NewReader("# note\n\nwindows internal/a FOMO-1 # why\ndarwin internal/b FOMO-1\n"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %v, err %v", entries, err)
	}
	all := []string{"cmd/x", "internal/a", "internal/b"}
	got, err := Packages(all, "windows", entries)
	if err != nil || strings.Join(got, " ") != "cmd/x internal/b" {
		t.Errorf("windows: %v, %v", got, err)
	}
	if got, _ := Packages(all, "linux", entries); len(got) != 3 {
		t.Errorf("linux leaves out nothing: %v", got)
	}
	if _, err := Packages([]string{"cmd/x"}, "windows", entries); err == nil {
		t.Error("an entry naming no package must be an error")
	}
	for _, bad := range []string{"windows internal/a", "linux internal/a FOMO-1", "windows internal/a nokey", "windows a FOMO-1\nwindows a FOMO-2"} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// Added is what the guard fails on: a new entry, not a removed one or a changed key.
func TestAdded(t *testing.T) {
	base := []Entry{{"windows", "a", "FOMO-1"}, {"darwin", "a", "FOMO-1"}}
	if got := Added(base, []Entry{{"windows", "a", "FOMO-2"}}); len(got) != 0 {
		t.Errorf("a removal or a new key adds nothing: %v", got)
	}
	if got := Added(base, append(base, Entry{"windows", "b", "FOMO-1"})); len(got) != 1 || got[0].Package != "b" {
		t.Errorf("added: %v", got)
	}
}
