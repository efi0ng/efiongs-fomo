package progresslog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The spool file's shape: {"key","text"} as UTF-8 JSON (no escapes that add bytes), named by the key's last part, whole or
// absent (nothing but that file is left), a taken name refused, and a file the relay would refuse not written.
func TestTheSpoolFileIsTheRelaysJSONWholeAndNeverReplaced(t *testing.T) {
	spool := Spool{filepath.Join(t.TempDir(), "spool")}
	text := "café <b> & more\n"
	if put, err := spool.PutNew(context.Background(), demoKey, text); !put || err != nil {
		t.Fatalf("put %v, %v", put, err)
	}
	name := filepath.Join(spool.Folder, "1797178599972-STEP-1-executor-67c523.json")
	data, _ := os.ReadFile(name)
	if want := `{"key":"` + demoKey + `","text":"caf` + "é" + ` <b> & more\n"}`; string(data) != want {
		t.Errorf("file %s, want %s", data, want)
	}
	if left, _ := filepath.Glob(filepath.Join(spool.Folder, ".*")); len(left) != 0 {
		t.Errorf("left aside: %v", left)
	}
	if put, err := spool.PutNew(context.Background(), demoKey, "other"); put || err != nil {
		t.Errorf("a taken name: %v, %v", put, err)
	}
	if after, _ := os.ReadFile(name); string(after) != string(data) {
		t.Error("a taken name was written over")
	}
	// a writer that passed the check above before the file existed still cannot replace it
	if put, err := create(name, []byte("late")); put || err != nil {
		t.Errorf("a name taken meanwhile: %v, %v", put, err)
	}
	if after, _ := os.ReadFile(name); string(after) != string(data) {
		t.Error("a name taken meanwhile was written over")
	}
	// 6 bytes of escape for each control character: the relay's 32 KB message is passed before the text's 16 KB
	if _, err := spool.PutNew(context.Background(), strings.Replace(demoKey, "67c523", "000000", 1), strings.Repeat("\x01", 6000)); err == nil {
		t.Error("a message the relay would refuse was written")
	}
}

// The relay's three outcomes, oldest first: sent (exit 0: the file goes), refused for good (exit 3: only that file moves to
// refused/), not delivered (exit 1: it and the rest wait). Each file is scanned before it is sent, and what waits says why
// without cistore's words. The writer's own entry refused for good is told apart.
func TestTheRelaySendsOldestFirstAndKeepsWhatItCannotSend(t *testing.T) {
	fakeProgramsOn(t)
	dir := t.TempDir()
	t.Setenv("FAKE_LOG", filepath.Join(dir, "calls"))
	token := filepath.Join(dir, "token.json")
	relay := Relay{TokenFile: token, Cistore: []string{os.Args[0]}, Scanner: Gitleaks{Program: os.Args[0]}}
	for _, f := range []struct{ name, text string }{{"3-S-r-c.json", "three"}, {"1-S-r-a.json", "one AKIAFAKEKEY"}, {"2-S-r-b.json", "two"}, {"4-S-r-d.json", "four"}} {
		put(t, relay.Spool().Folder, f.name, f.text)
	}
	if out := relay.Send(context.Background()); out.Sent != 0 || out.Waiting != 4 || !strings.Contains(out.Reason, "no relay token") {
		t.Errorf("without a token file: %+v", out)
	}
	os.WriteFile(token, []byte("{}"), 0o600)
	t.Setenv("FAKE_CODES", "2-S-r-b.json=3,3-S-r-c.json=1")
	out := relay.Send(context.Background())
	if out.Sent != 1 || out.Refused != 1 || out.Waiting != 2 || len(out.RefusedNames) != 1 || out.RefusedNames[0] != "2-S-r-b.json" || out.Reason == "" {
		t.Errorf("outcome %+v", out)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if got := strings.Count(string(calls), "\n"); got != 3 || !strings.HasPrefix(string(calls), "1-S-r-a.json\t") || strings.Contains(string(calls), "AKIAFAKE") || !strings.Contains(string(calls), "one [REDACTED]") {
		t.Errorf("calls (oldest first, 4 not tried, the secret redacted): %q", calls)
	}
	left := names(relay.Spool().Queued())
	if strings.Join(left, " ") != "3-S-r-c.json 4-S-r-d.json" || !exists(filepath.Join(relay.Spool().Folder, RefusedFolder, "2-S-r-b.json")) {
		t.Errorf("left %v", left)
	}
	// a refused file that cannot be moved to refused/ stays queued and counted, and is the writer's to hear of
	stuck := Relay{TokenFile: filepath.Join(t.TempDir(), "token.json"), Cistore: []string{os.Args[0]}, Scanner: clean{}}
	os.WriteFile(stuck.TokenFile, []byte("{}"), 0o600)
	put(t, stuck.Spool().Folder, "5-S-r-e.json", "five")
	os.WriteFile(filepath.Join(stuck.Spool().Folder, RefusedFolder), []byte("a file, not a folder"), 0o600)
	t.Setenv("FAKE_CODES", "5-S-r-e.json=3")
	if o := stuck.Send(context.Background()); o.Waiting != 1 || o.Refused != 0 || len(o.RefusedNames) != 1 || o.Reason == "" || len(names(stuck.Spool().Queued())) != 1 {
		t.Errorf("a refused file that cannot move: %+v", o)
	}
	// the writer's own entry, refused for good
	t.Setenv("FAKE_CODES", "1797178599972-STEP-1-executor-000000.json=3")
	w := writerFor(relay.Spool(), clean{}, env(), "000000")
	w.Relay = &relay
	res, err := w.Append(context.Background(), Request{Step: "STEP-1", Role: "executor", Text: "mine"})
	if err != nil || !res.RefusedForGood || res.Relay.Sent != 2 || len(names(relay.Spool().Queued())) != 0 { // the two that waited went first
		t.Errorf("own entry refused: %+v, %v", res, err)
	}
}

func put(t *testing.T, folder, name, text string) {
	t.Helper()
	os.MkdirAll(folder, 0o755)
	if err := os.WriteFile(filepath.Join(folder, name), encode(Entry{Key: "progress/p/entries/" + strings.TrimSuffix(name, ".json") + ".md", Text: text}), 0o600); err != nil {
		t.Fatal(err)
	}
}

func names(paths []string) []string {
	var out []string
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }
