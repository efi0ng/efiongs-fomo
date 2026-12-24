package main

import (
	"bytes"
	"os"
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
	if got := answer(t, e, "opencode"); got != "missing" { // no store at all
		t.Errorf("no store: %s", got)
	}
	if _, err := os.Stat(e.opencodeDB()); err == nil {
		t.Fatal("has made OpenCode's database")
	}
	makeDB(t, e,
		`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('a', 'anthropic', 'x', '{}', 1)`,
		`INSERT INTO credential (id, integration_id, label, value, active) VALUES ('o', 'openai', 'x', '{}', 0)`)
	if got := answer(t, e, "opencode"); got != "missing" { // only another entry, and an inactive row
		t.Errorf("a store without a usable openai entry: %s", got)
	}
	if code, _ := push(t, e, payloadJSON("opencode", token)); code != 0 {
		t.Fatalf("the push failed with %d", code)
	}
	if got := answer(t, e, "opencode"); got != "present" {
		t.Errorf("after a push: %s", got)
	}
	var out bytes.Buffer
	for _, harness := range []string{"pi", "codex"} {
		out.Reset()
		if code := run([]string{"has", harness}, strings.NewReader(""), &out, e); code != exitUsage || !strings.Contains(out.String(), "usage:") {
			t.Errorf("has %s: exit %d, %q", harness, code, out.String())
		}
	}
}
