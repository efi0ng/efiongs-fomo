package agentcheck

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestUnlistedProviderIsNotCheckedNorCalledWrong(t *testing.T) {
	list := func(h string) ([]string, error) { return []string{"anthropic/a", "a"}, nil }
	got := Check([]Entry{
		{"opencode", "c", "openai/gpt-x"}, {"opencode", "d", "openai/gpt-y:high"}, {"opencode", "e", "anthropic/bad"},
		{"pi", "", "openai/gpt-x"},
	}, list)
	if len(got) != 3 {
		t.Fatalf("warnings = %q; want one per harness and unlisted provider, and one for the wrong model", got)
	}
	for i, h := range []string{"opencode", "", "pi"} {
		if i == 1 {
			continue
		}
		if w := got[i]; !strings.Contains(w, h+`: models of provider "openai" are not checked`) || !strings.Contains(w, "not logged in") || strings.Contains(w, "gpt-") {
			t.Errorf("warning %d = %q; want the provider unchecked for %s, no model named", i, w, h)
		}
	}
	if !strings.Contains(got[1], `model "anthropic/bad" is not one opencode takes`) {
		t.Errorf("warning 1 = %q; a listed provider's unknown model is still wrong", got[1])
	}
}

func TestEmptyListingSaysNotLoggedIn(t *testing.T) {
	for _, models := range [][]string{nil, {}} {
		got := Check([]Entry{{"pi", "", "openai/gpt-x"}, {"pi", "a", "gpt-y"}}, func(string) ([]string, error) { return models, nil })
		if len(got) != 1 || !strings.Contains(got[0], "pi lists no models (not logged in") || strings.Contains(got[0], "gpt-") {
			t.Errorf("listing %#v: warnings = %q; want one saying nothing is checked, no model named", models, got)
		}
	}
}

func TestPIWithNoLoginListsNothing(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "pi"), []byte("#!/bin/sh\necho 'provider model context max-out thinking images'\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	got := Check([]Entry{{"pi", "a", "openai/gpt-x"}}, Exec(5*time.Second))
	if len(got) != 1 || !strings.Contains(got[0], "not logged in") {
		t.Errorf("warnings = %q; want the not-logged-in warning", got)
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

// fakeOpencode puts an `opencode` on PATH that lists one model only for `models --standalone` and fails otherwise,
// as OpenCode 2 does when its managed service port is taken.
func fakeOpencode(t *testing.T) {
	bin := t.TempDir()
	name, script := "opencode", "#!/bin/sh\n[ \"$1 $2\" = \"models --standalone\" ] && echo x/y || exit 1\n"
	if runtime.GOOS == "windows" {
		name, script = "opencode.cmd", "@echo off\r\nif \"%1 %2\"==\"models --standalone\" (echo x/y& exit /b 0)\r\nexit /b 1\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestOpenCodeListsStandalone(t *testing.T) {
	fakeOpencode(t)
	got := Check([]Entry{{"opencode", "a", "x/y"}}, Exec(10*time.Second))
	if len(got) != 0 {
		t.Errorf("warnings = %q; want none: the listing must use `opencode models --standalone`", got)
	}
}
