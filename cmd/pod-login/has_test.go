package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func answer(t *testing.T, e env, harness string) string {
	t.Helper()
	var out bytes.Buffer
	if code := run([]string{"has", harness}, strings.NewReader(""), &out, e); code != 0 {
		t.Fatalf("has %s: exit %d: %q", harness, code, out.String())
	}
	if strings.Contains(out.String(), token) {
		t.Fatalf("a value reached the output: %q", out.String())
	}
	return strings.TrimSpace(out.String())
}

// Claim 2: `has` answers from the "openai" entry of the harness's own store, not from the file being there, and changes nothing.
func TestHasAnswersFromTheOpenaiEntryNotFromTheFile(t *testing.T) {
	e := newEnv(t)
	pi := filepath.Join(e.home, ".pi", "agent", "auth.json")
	for harness, want := range map[string]string{"pi": "missing", "opencode": "missing"} { // no store at all
		if got := answer(t, e, harness); got != want {
			t.Errorf("no store, %s: %s", harness, got)
		}
	}
	if _, err := os.Stat(e.opencodeDB()); err == nil {
		t.Fatal("has made OpenCode's database")
	}
	os.MkdirAll(filepath.Dir(pi), 0o755)
	os.WriteFile(pi, []byte(`{"anthropic":{"type":"api_key","key":"`+token+`"}}`), 0o600)
	makeDB(t, e,
		`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('a', 'anthropic', 'x', '{}', 1)`,
		`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('o', 'openai', 'x', '{}', 0)`)
	for _, harness := range []string{"pi", "opencode"} { // the files are there: only another entry, and an inactive row
		if got := answer(t, e, harness); got != "missing" {
			t.Errorf("a store without a usable openai entry, %s: %s", harness, got)
		}
	}
	os.WriteFile(pi, []byte("not json"), 0o600)
	if got := answer(t, e, "pi"); got != "missing" {
		t.Errorf("a PI file that is not JSON: %s", got)
	}
	os.Remove(pi)
	if code, _ := push(t, e, payloadJSON("pi", token)); code != 0 {
		t.Fatalf("the push failed with %d", code)
	}
	for _, harness := range []string{"pi", "opencode"} {
		if got := answer(t, e, harness); got != "present" {
			t.Errorf("after a push, %s: %s", harness, got)
		}
	}
	var out bytes.Buffer
	if code := run([]string{"has", "codex"}, strings.NewReader(""), &out, e); code != exitUsage || !strings.Contains(out.String(), "usage:") {
		t.Errorf("an unknown harness: exit %d, %q", code, out.String())
	}
}
