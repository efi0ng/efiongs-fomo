package agentpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
)

func standIn(t *testing.T) string {
	pkg := map[string]string{"package.json": `{"pi":{"skills":["./skills/a"],"subagents":{"agents":["./agents"]}}}`}
	return agentpkgtest.NewRepo(t,
		agentpkgtest.Commit{Tag: "v1.9.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v1.10.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v1.2.0", Branch: "dev", Files: map[string]string{"package.json": pkg["package.json"], "unreleased": "x"}})
}

func TestResolve(t *testing.T) {
	repo := standIn(t)
	tag, latest, err := Resolve(repo, "")
	if err != nil || tag != "v1.10.0" || !latest {
		t.Fatalf("latest = %q %v %v; want v1.10.0 by number, not by text", tag, latest, err)
	}
	if tag, latest, err = Resolve(repo, "v1.2.0"); err != nil || tag != "v1.2.0" || latest {
		t.Fatalf("named = %q %v %v", tag, latest, err)
	}
	for _, bad := range []string{"v9.9.9", "main", "dev", "1.2.0"} {
		if _, _, err := Resolve(repo, bad); err == nil {
			t.Errorf("%q was accepted; only an existing vX.Y.Z tag may be placed", bad)
		}
	}
}

func TestFetchTagAndRefusedRef(t *testing.T) {
	repo, cache := standIn(t), t.TempDir()
	if _, err := Fetch(repo, "--upload-pack=x", cache); err == nil {
		t.Error("an option-shaped ref was passed to git")
	}
	pkg, err := Fetch(repo, "dev", cache)
	if err != nil || pkg.Released {
		t.Fatalf("branch by hand = %+v %v", pkg, err)
	}
	if _, err := os.Stat(filepath.Join(pkg.Dir, "unreleased")); err != nil {
		t.Error("the branch was not cloned")
	}
	other := agentpkgtest.NewRepo(t, agentpkgtest.Commit{Tag: "v1.9.0", Files: map[string]string{"package.json": "{}", "fork": "x"}})
	a, errA := Fetch(repo, "v1.9.0", cache)
	b, errB := Fetch(other, "v1.9.0", cache)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "fork")); err != nil || a.Dir == b.Dir {
		t.Errorf("the same tag of another repository was served from the first one's cache: %s %s", a.Dir, b.Dir)
	}
	if _, err := Fetch(repo, "v9.9.9", cache); err == nil || !strings.Contains(err.Error(), "v9.9.9") {
		t.Errorf("an unknown tag was fetched: %v", err)
	}
}
