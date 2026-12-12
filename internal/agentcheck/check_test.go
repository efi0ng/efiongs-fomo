package agentcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckWarnsAndNeverStops(t *testing.T) {
	list := func(h string) ([]string, error) { return []string{"openai/good", "good"}, nil }
	got := Check([]Entry{
		{"claude", "", "opus"}, {"claude", "a", "claude-opus-4-5[1m]"}, {"claude", "b", "gpt-x"},
		{"opencode", "c", "openai/good"}, {"opencode", "d", "openai/bad"}, {"pi", "", "good:high"}, {"pi", "e", "nope"},
	}, list)
	want := []string{`claude: agent b: model "gpt-x"`, `opencode: agent d: model "openai/bad"`, `pi: agent e: model "nope"`}
	if len(got) != len(want) {
		t.Fatalf("warnings = %q", got)
	}
	for i, w := range want {
		if !strings.Contains(got[i], w) || !strings.Contains(got[i], "default model will be used") {
			t.Errorf("warning %d = %q, want %q and the default", i, got[i], w)
		}
	}
}

func TestListingTimeoutIsOnlyAWarning(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	start := time.Now()
	got := Check([]Entry{{"opencode", "a", "x/y"}, {"opencode", "b", "x/z"}}, Exec(200*time.Millisecond))
	if len(got) != 1 || !strings.Contains(got[0], "could not list") || !strings.Contains(got[0], "opencode") {
		t.Errorf("warnings = %q; want one for the listing, not one per model", got)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the listing was not bounded")
	}
}
