package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The job exits 2 when it is not told what it needs, and 0 with a refusal in its answer (nothing started) when a key is missing: the job service reads
// the answer, not the exit status.
func TestRunNeedsItsFlagsAndLeavesARefusalAsItsAnswer(t *testing.T) {
	if code, _, errs := call(t, "", "run", "--dir", t.TempDir(), "20261221-030000", "a.md"); code != 2 || !strings.Contains(errs, "needs --target") {
		t.Fatalf("without flags: %d %q", code, errs)
	}
	dir := t.TempDir()
	secrets := filepath.Join(dir, "secrets.env")
	if err := os.WriteFile(secrets, []byte("OTHER=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := call(t, "", "run", "--dir", dir, "--target", "main", "--repo", "r", "--settings", "s.toml", "--session", "t.toml", "--secrets", secrets,
		"--client-id-secret", "ID", "--key-file-secret", "KEY", "--review", "/bin/false", "--pool-login", "/creds", "20261221-030000", "a.md")
	answer, err := os.ReadFile(filepath.Join(dir, "map-caretaker", "job.json"))
	if code != 0 || errs != "" || err != nil || !strings.Contains(string(answer), "ID is not in the secrets file") || !strings.Contains(out, "refused, nothing paid") {
		t.Fatalf("a missing key: %d %q %q %v\n%s", code, out, errs, err, answer)
	}
}
