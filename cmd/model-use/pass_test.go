package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
)

func passOf(t *testing.T, dir string, extra ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runCase(t, append([]string{"pass", "--data", dir}, extra...), time.Now())
}

// Claim 1 (the Step 2 fixture's hand totals): the folder's whole spend, a subagent's session and a fork's own total
// included, is one line. By hand: top's 1M- and 500k-token messages at the long rates (5.5 + 2.75) and its rest's
// recorded 0.01; kid's 200k input (0.4); the fork's 300k-input total, summed, at the short rates (0.7): 9.36.
func TestPassIsTheFoldersWholeSpendWithSubagentsAndAForksOwnTotal(t *testing.T) {
	home := buildHome(t, "opencode-totals")
	out, errs, code := passOf(t, filepath.Dir(opencodePath(home)))
	r, ok := passreading.Last(out)
	if code != 0 || !ok || strings.Count(out, "\n") != 1 || r.Usd == nil || *r.Usd != 9.36 || r.Input != 2002000 || r.Output != 160100 || len(r.Unpriced) != 0 {
		t.Fatalf("exit %d, %+v (usd %v), stderr %q: %s", code, r, r.Usd, errs, out)
	}
}

// Claim 2: a folder with no database, or a database that cannot be read in full, gives no line and a failure: never a
// line of zeros that a caller would take for a pass that spent nothing.
func TestPassFromAFolderWithNoReadableDatabaseIsNoLineNeverZero(t *testing.T) {
	empty := t.TempDir()
	notokens := filepath.Dir(opencodePath(buildHome(t, "opencode-notokens")))
	notDB := t.TempDir()
	if err := os.WriteFile(filepath.Join(notDB, "opencode.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"no database": empty, "no token columns": notokens, "not a database": notDB} {
		out, errs, code := passOf(t, dir)
		if code != exitFailed || out != "" || errs == "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errs)
		}
	}
}
