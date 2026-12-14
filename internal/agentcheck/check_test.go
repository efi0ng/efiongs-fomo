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

func TestPIModelFollowsPIsOpenAILogin(t *testing.T) {
	codex := []string{"openai-codex/gpt-6", "gpt-6", "anthropic/x", "x"}
	both := append([]string{"openai/gpt-6", "gpt-6"}, codex...)
	cases := []struct {
		name   string
		models []string
		model  string
		want   string
	}{
		{"ChatGPT login only: codex", codex, "openai/gpt-6", "openai-codex/gpt-6"},
		{"the level stays", codex, "openai/gpt-6:high", "openai-codex/gpt-6:high"},
		{"an openai login keeps openai", both, "openai/gpt-6:high", "openai/gpt-6:high"},
		{"no OpenAI login at all: as written", []string{"anthropic/x", "x"}, "openai/gpt-6", "openai/gpt-6"},
		{"no listing: as written", nil, "openai/gpt-6", "openai/gpt-6"},
		{"another provider: as written", codex, "anthropic/x", "anthropic/x"},
		{"already codex: as written", codex, "openai-codex/gpt-6", "openai-codex/gpt-6"},
	}
	for _, c := range cases {
		if got := PIModel(c.models, c.model); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMemoAsksOncePerHarness(t *testing.T) {
	calls := 0
	list := Memo(func(h string) ([]string, error) { calls++; return []string{h + "/m"}, nil })
	list("pi")
	list("pi")
	if got, _ := list("opencode"); calls != 2 || len(got) != 1 || got[0] != "opencode/m" {
		t.Errorf("calls %d, opencode answered %q", calls, got)
	}
}
