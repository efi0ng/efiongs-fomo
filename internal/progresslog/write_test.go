package progresslog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const demoKey = "progress/demo-1-sample/entries/1797178599972-STEP-1-executor-67c523.md"

// Claim 1 (the relay refuses for good what does not fit its key pattern, on every pod) and claim 6 (a bad step or role, an
// empty text and a name that is not a plan are refused): every key at the longest step, role and plan name is accepted by
// the relay's own check, and each bad input is refused before anything is written.
func TestEveryKeyFitsTheRelaysPatternAndBadInputIsRefused(t *testing.T) {
	long := strings.Repeat("a", WordMax)
	slug := strings.Repeat("p", 100)
	spool := Spool{t.TempDir()}
	w := writerFor(spool, clean{}, env(), "abcdef")
	w.Git = func(_ string, args ...string) string {
		return map[bool]string{true: "wip/" + slug, false: "83bb9ad791b8"}[args[0] == "branch"]
	}
	res, err := w.Append(context.Background(), Request{Step: long, Role: long, Text: "note"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(spool.Folder, fileName(res.Key)))
	if e, why := Check(data); why != "" || e.Key != res.Key || !KeyPattern.MatchString(res.Key) {
		t.Fatalf("the longest key %q was refused: %s", res.Key, why)
	}
	for name, r := range map[string]Request{
		"a step over the limit":  {Step: long + "a", Role: "executor", Text: "x"},
		"a step with a space":    {Step: "STEP 1", Role: "executor", Text: "x"},
		"a role with a slash":    {Step: "STEP-1", Role: "a/b", Text: "x"},
		"an empty role":          {Step: "STEP-1", Role: "", Text: "x"},
		"an empty text":          {Step: "STEP-1", Role: "executor", Text: " \n"},
		"text that is not UTF-8": {Step: "STEP-1", Role: "executor", Text: "\xff"},
		"a plan in capitals":     {Step: "STEP-1", Role: "executor", Plan: "Demo", Text: "x"},
		"a plan with a dot":      {Step: "STEP-1", Role: "executor", Plan: "a.b", Text: "x"},
	} {
		sink := memSink{}
		_, err := writerFor(sink, clean{}, env(), "abcdef").Append(context.Background(), r)
		var refused Refused
		if !errors.As(err, &refused) || len(sink) != 0 {
			t.Errorf("%s: err %v, written %v", name, err, sink)
		}
	}
	w.Git = func(string, ...string) string { return "main" }
	if _, err := w.Append(context.Background(), Request{Step: "S", Role: "r", Text: "x"}); !errors.As(err, new(Refused)) {
		t.Errorf("a checkout off wip/<plan> without --plan: %v", err)
	}
}

// The entry's shape (two header lines, a blank line, the text), the key, the retry on a taken name (at most 3 tries), and
// the 16 KB limit with the header counted.
func TestAnEntryHasTheTwoLineHeaderTheRetryAndTheCap(t *testing.T) {
	getenv := env("CLAUDE_CODE_SESSION_ID", "sess-1", "PI_PROVIDER", "prov", "PI_MODEL", "m1")
	sink := memSink{demoKey: "taken"}
	res, err := writerFor(sink, clean{}, getenv, "67c523", "aaaaaa").Append(context.Background(), Request{Step: "STEP-1", Role: "executor", Text: "a note\n\n"})
	if err != nil {
		t.Fatal(err)
	}
	const want = "## 2026-12-13T16:16:39.972Z | step STEP-1 | executor\nsession sess-1 | harness claude-code | model prov/m1 | head 83bb9ad791b8\n\na note\n"
	if res.Key != strings.Replace(demoKey, "67c523", "aaaaaa", 1) || sink[res.Key] != want || sink[demoKey] != "taken" {
		t.Errorf("key %s, entry %q, taken one %q", res.Key, sink[res.Key], sink[demoKey])
	}
	_, err = writerFor(memSink{demoKey: "x"}, clean{}, getenv, "67c523").Append(context.Background(), Request{Step: "STEP-1", Role: "executor", Text: "n"})
	if !errors.As(err, new(Refused)) || !strings.Contains(err.Error(), "no free entry name") {
		t.Errorf("a name taken on every try: %v", err)
	}
	room := TextMax - len(Header(1797178599972, "STEP-1", "executor", "unknown", "unknown", "unknown", "83bb9ad791b8")) - 1 // the text's own newline
	for text, ok := range map[string]bool{strings.Repeat("x", room): true, strings.Repeat("x", room+1): false} {
		sink := memSink{}
		_, err := writerFor(sink, clean{}, env(), "abcdef").Append(context.Background(), Request{Step: "STEP-1", Role: "executor", Text: text})
		if (err == nil) != ok || (err == nil) != (len(sink) == 1) {
			t.Errorf("%d bytes of text: ok=%v err=%v written=%d", len(text), ok, err, len(sink))
		}
	}
}

// Claim 3 (after a redaction the writer is told the count, not the text) and the refusal when the scan cannot run: gitleaks
// is started for real (the test binary), with the arguments the real one gets.
func TestASecretIsRedactedEverywhereAndAScanThatCannotRunRefusesTheEntry(t *testing.T) {
	fakeProgramsOn(t)
	scanner := Gitleaks{Program: os.Args[0]}
	sink := memSink{}
	res, err := writerFor(sink, scanner, env(), "abcdef").Append(context.Background(),
		Request{Step: "STEP-1", Role: "executor", Model: "AKIAFAKEMODEL1", Text: "key AKIAFAKEONE and again AKIAFAKEONE, then AKIAFAKEONEMORE"})
	if err != nil {
		t.Fatal(err)
	}
	text := sink[res.Key]
	if res.Redacted != 4 || strings.Contains(text, "AKIAFAKE") || strings.Count(text, Redacted) != 4 || !strings.Contains(text, "model [REDACTED] |") {
		t.Errorf("redacted %d, entry %q", res.Redacted, text)
	}
	for name, program := range map[string]string{"fail": os.Args[0], "garbled": os.Args[0], "empty-secret": os.Args[0], "unfound-secret": os.Args[0], "absent": filepath.Join(t.TempDir(), "gitleaks")} {
		t.Setenv("FAKE_GITLEAKS", name)
		sink := memSink{}
		_, err := writerFor(sink, Gitleaks{Program: program}, env(), "abcdef").Append(context.Background(), Request{Step: "STEP-1", Role: "executor", Text: "AKIAFAKESECRET"})
		if !errors.As(err, new(Refused)) || len(sink) != 0 || strings.Contains(err.Error(), "AKIAFAKE") {
			t.Errorf("a scan that is %s: err %v, written %v", name, err, sink)
		}
	}
}
