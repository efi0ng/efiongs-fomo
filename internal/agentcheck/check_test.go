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
		{"opencode", "c", "openai/good"}, {"opencode", "d", "openai/bad"},
	}, list)
	want := []string{`claude: agent b: model "gpt-x"`, `opencode: agent d: model "openai/bad"`}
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
	}, list)
	if len(got) != 2 {
		t.Fatalf("warnings = %q; want one for the unlisted provider, and one for the wrong model", got)
	}
	if w := got[0]; !strings.Contains(w, `opencode: models of provider "openai" are not checked`) || !strings.Contains(w, "not logged in") || strings.Contains(w, "gpt-") {
		t.Errorf("warning 0 = %q; want the provider unchecked for opencode, no model named", w)
	}
	if !strings.Contains(got[1], `model "anthropic/bad" is not one opencode takes`) {
		t.Errorf("warning 1 = %q; a listed provider's unknown model is still wrong", got[1])
	}
}

func TestEmptyListingSaysNotLoggedIn(t *testing.T) {
	for _, models := range [][]string{nil, {}} {
		got := Check([]Entry{{"opencode", "", "openai/gpt-x"}, {"opencode", "a", "gpt-y"}}, func(string) ([]string, error) { return models, nil })
		if len(got) != 1 || !strings.Contains(got[0], "opencode lists no models (not logged in") || strings.Contains(got[0], "gpt-") {
			t.Errorf("listing %#v: warnings = %q; want one saying nothing is checked, no model named", models, got)
		}
	}
}

func TestMemoAsksOncePerHarness(t *testing.T) {
	calls := 0
	list := Memo(func(h string) ([]string, error) { calls++; return []string{h + "/m"}, nil })
	list("claude")
	list("claude")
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
