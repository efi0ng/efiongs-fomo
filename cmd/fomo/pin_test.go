package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/pin"
)

const (
	oldPin  = `{"suite":"v0.1.0","tools":{"alpha":{"version":"1.2.0","files":{}},"beta":{"version":"0.3.0","files":{}}}}`
	nextPin = "{\n  \"suite\": \"v0.2.0\",\n  \"tools\": {\n    \"alpha\": {\"version\": \"2.0.0\", \"files\": {}},\n    \"beta\": {\"version\": \"0.3.1\", \"files\": {}}\n  }\n}\n"
)

// pinPullRequest serves, as GitHub's API, the pull request a pin workflow would open from what `fomo pin` wrote: the
// pin, the change file and the message, and the suite's release with its manifest published by the release bot.
func pinPullRequest(t *testing.T, change, message string) string {
	t.Helper()
	routes := map[string]any{
		"/repos/o/r/pulls/7":                                map[string]any{"head": map[string]string{"sha": "h1"}, "base": map[string]string{"sha": "b0"}},
		"/repos/o/r/pulls/7/files":                          []map[string]string{{"filename": pin.ManifestPath, "status": "modified"}, {"filename": pin.ChangeFilePath("v0.2.0"), "status": "added"}},
		"/repos/o/r/pulls/7/commits":                        []map[string]any{{"commit": map[string]string{"message": message}}},
		"/repos/" + pin.SuiteRepo + "/releases/tags/v0.2.0": nil,
	}
	var base string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case path == "/repos/o/r/contents/"+pin.ManifestPath && r.URL.Query().Get("ref") == "b0":
			w.Write([]byte(oldPin))
		case path == "/repos/o/r/contents/"+pin.ManifestPath:
			w.Write([]byte(nextPin))
		case path == "/repos/o/r/contents/"+pin.ChangeFilePath("v0.2.0"):
			w.Write([]byte(change))
		case path == "/asset":
			w.Write([]byte(nextPin))
		case strings.Contains(path, "/releases/tags/"):
			json.NewEncoder(w).Encode(map[string]any{"author": map[string]string{"login": pin.ReleaseBot},
				"assets": []map[string]any{{"name": "manifest.json", "url": base + "/asset", "uploader": map[string]string{"login": pin.ReleaseBot}}}})
		case routes[path] != nil:
			json.NewEncoder(w).Encode(routes[path])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	base = s.URL
	return base
}

// Claim 7: the change file and message `fomo pin` writes are the ones `fomo pin check` accepts; plain `fomo pin` writes
// the pin alone and prints the same lines.
func TestTheChangeFileAndMessagePinWritesArePureAndAPlainPinWritesOnlyThePin(t *testing.T) {
	var started []string
	e := testEnv(t, t.TempDir(), srv(t, map[string]string{"/download/v0.2.0/manifest.json": nextPin}), &started)
	dir := t.TempDir()
	path := filepath.Join(dir, "tools-manifest.json")
	os.WriteFile(path, []byte(oldPin), 0o644)

	plain, _, code := runIn(t, e, "pin", "--manifest", path, "v0.2.0")
	if entries, _ := os.ReadDir(dir); code != 0 || len(entries) != 1 {
		t.Fatalf("a plain pin: exit %d, %d files in the folder", code, len(entries))
	}
	os.WriteFile(path, []byte(oldPin), 0o644)
	changes, message := filepath.Join(dir, "changes"), filepath.Join(dir, "message")
	out, errs, code := runIn(t, e, "pin", "--manifest", path, "--change-dir", changes, "--message", message, "v0.2.0")
	if code != 0 || out != plain {
		t.Fatalf("with the flags: exit %d\n%s%s\nplain:\n%s", code, out, errs, plain)
	}
	change, err := os.ReadFile(filepath.Join(changes, "pin-suite-v0.2.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(message)
	if !strings.HasPrefix(string(change), "MAJOR\n\nsuite v0.1.0 -> v0.2.0\nalpha 1.2.0 -> 2.0.0  MAJOR\n") || string(text) != pin.CommitMessage("v0.2.0", true) {
		t.Errorf("change file %q, message %q", change, text)
	}

	e.api = pinPullRequest(t, string(change), string(text))
	for _, c := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"--repo", "o/r", "--pr", "7", "--sha", "h1"}, 0, "pincheck: pure pin\n"},
		{[]string{"--repo", "o/r", "--pr", "7", "--sha", "h0"}, 1, "pincheck: not pure: the pull request head is h1, not the checked h0\n"},
		{[]string{"--repo", "o/r", "--pr", "8", "--sha", "h1"}, 1, "pincheck: not pure: could not read the pull request: "},
	} {
		// The reason is one line on stdout, which the workflow takes; the log is on stderr.
		out, errs, code := runIn(t, e, append([]string{"pin", "check"}, c.args...)...)
		if code != c.code || !strings.HasPrefix(out, c.out) || strings.Count(out, "\n") != 1 || !strings.Contains(errs, " requests to GitHub; allowance ") {
			t.Errorf("%v: exit %d\n%s\nstderr:\n%s", c.args, code, out, errs)
		}
	}
	if _, errs, code := runIn(t, e, "pin", "check", "--repo", "o/r"); code != 2 || !strings.Contains(errs, "usage") {
		t.Errorf("missing flags: exit %d\n%s", code, errs)
	}
	if out, _, code := runIn(t, e, "pin", "release-bot"); code != 0 || out != pin.ReleaseBot+"\n" {
		t.Errorf("release-bot: exit %d %q", code, out)
	}
}
