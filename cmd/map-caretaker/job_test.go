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
	if code, _, errs := call(t, "", "run", "--dir", t.TempDir(), "20261221-030000", "a.md"); code != 2 || !strings.Contains(errs, "needs --") {
		t.Fatalf("without flags: %d %q", code, errs)
	}
	dir := t.TempDir()
	secrets := filepath.Join(dir, "secrets.env")
	if err := os.WriteFile(secrets, []byte("OTHER=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := call(t, "", "run", "--dir", dir, "--project", t.TempDir(), "--repo", "r", "--session", "t.toml", "--secrets", secrets,
		"--client-id-secret", "ID", "--key-file-secret", "KEY", "--review", "/bin/false", "--pool-login", "/creds", "20261221-030000", "a.md")
	answer, err := os.ReadFile(filepath.Join(dir, "map-caretaker", "job.json"))
	if code != 0 || errs != "" || err != nil || !strings.Contains(string(answer), "ID is not in the secrets file") || !strings.Contains(out, "refused, nothing paid") {
		t.Fatalf("a missing key: %d %q %q %v\n%s", code, out, errs, err, answer)
	}
}

// The third argument of run is a dropped pull request's number, digits only; anything else is refused before the job starts.
func TestRunRefusesAThirdArgumentThatIsNotDigits(t *testing.T) {
	flags := []string{"run", "--dir", t.TempDir(), "--project", t.TempDir(), "--repo", "r", "--session", "t.toml", "--secrets", "x.env",
		"--client-id-secret", "ID", "--key-file-secret", "KEY", "--review", "/bin/false", "--pool-login", "/creds", "20261221-030000", "a.md"}
	for _, bad := range []string{"12a", "-7", "0", "7 ", "99999999999999999999"} {
		if code, _, errs := call(t, "", append(flags, bad)...); code != 2 || !strings.Contains(errs, "must be a pull request number") {
			t.Errorf("%q: %d %q", bad, code, errs)
		}
	}
	if code, _, errs := call(t, "", append(flags, "7", "8")...); code != 2 || !strings.Contains(errs, "needs the run id and the card") {
		t.Errorf("a fourth argument: %d %q", code, errs)
	}
}

// The branch audited and the settings file come from the project's copy alone: run takes neither on its command line.
func TestRunRefusesATargetOrASettingsFileOfItsOwn(t *testing.T) {
	for _, flag := range []string{"--target", "--settings"} {
		dir := t.TempDir()
		code, _, errs := call(t, "", "run", "--dir", dir, "--project", t.TempDir(), flag, "main", "--repo", "r", "--session", "t.toml", "--secrets", "x.env",
			"--client-id-secret", "ID", "--key-file-secret", "KEY", "--review", "/bin/false", "--pool-login", "/creds", "20261221-030000", "a.md")
		if code != 2 || !strings.Contains(errs, "flag provided but not defined: -"+flag[2:]) {
			t.Errorf("%s: %d %q", flag, code, errs)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: wrote %v", flag, entries)
		}
	}
}
