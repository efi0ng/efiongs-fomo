package agentpkg

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
)

func standIn(t *testing.T) string {
	pkg := map[string]string{"package.json": `{"pi":{"skills":["./skills/a"],"subagents":{"agents":["./agents"]}}}`}
	return agentpkgtest.NewRepo(t,
		agentpkgtest.Commit{Tag: "v1.9.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v1.10.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v1.2.0", Branch: "dev", Files: map[string]string{"package.json": pkg["package.json"], "unreleased": "x"}})
}

func req(t *testing.T, text string) agentconf.Requirement {
	t.Helper()
	r, err := agentconf.ParseRequirement(text)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestResolve(t *testing.T) {
	repo := standIn(t)
	tag, latest, err := Resolve(repo, req(t, ""))
	if err != nil || tag != "v1.10.0" || !latest {
		t.Fatalf("latest = %q %v %v; want v1.10.0 by number, not by text", tag, latest, err)
	}
	for text, want := range map[string]string{"v1.2.0": "v1.2.0", "1.9.0": "v1.9.0", "^1.2.0": "v1.10.0", "~1.9.0": "v1.9.0", ">=1.9.0": "v1.10.0"} {
		if tag, latest, err := Resolve(repo, req(t, text)); err != nil || tag != want || latest {
			t.Errorf("%s = %q %v %v; want the highest match %s", text, tag, latest, err, want)
		}
	}
	for _, bad := range []string{"v9.9.9", "^2.0.0", "~1.3.0"} {
		if _, _, err := Resolve(repo, req(t, bad)); err == nil || !strings.Contains(err.Error(), "v1.10.0") {
			t.Errorf("%q was accepted, or the error names no release: %v", bad, err)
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

func TestCachedReleaseNeedsNoNetworkAndACutOffFetchIsNotReused(t *testing.T) {
	repo, cache := standIn(t), t.TempDir()
	if _, err := Fetch(repo, "v1.9.0", cache); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	pkg, ok := Cached(repo, "v1.9.0", cache)
	if !ok || len(pkg.Commit) != 40 {
		t.Fatalf("a fetched release is not served from the cache with its commit: %+v %v", pkg, ok)
	}
	// What a clone killed part-way leaves: a folder under the temporary name, and one without the manifest.
	os.MkdirAll(filepath.Join(cache, ".fetch-dead", "clone"), 0o755)
	fresh := standIn(t)
	half := cacheDir(fresh, "v1.10.0", cache)
	os.MkdirAll(half, 0o755)
	os.WriteFile(filepath.Join(half, "README"), []byte("half"), 0o644)
	if _, ok := Cached(fresh, "v1.10.0", cache); ok {
		t.Error("a cut-off clone was taken for a complete release")
	}
	got, err := Fetch(fresh, "v1.10.0", cache)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got.Dir, "package.json")); err != nil {
		t.Error("the release was not fetched afresh")
	}
}

func TestConcurrentFetchesNeverRemoveACompleteRelease(t *testing.T) {
	repo, cache := standIn(t), t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if pkg, err := Fetch(repo, "v1.9.0", cache); err != nil {
				t.Error(err)
			} else if _, err := os.Stat(filepath.Join(pkg.Dir, "package.json")); err != nil {
				t.Errorf("a release Fetch returned is not whole: %v", err)
			}
		}()
	}
	wg.Wait()
	// Once whole, a release stays whole however many fetches follow.
	for i := 0; i < 3; i++ {
		if _, err := Fetch(repo, "v1.9.0", cache); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPruneKeepsThePlacedReleaseAndTheNewestOthersOfOneRepository(t *testing.T) {
	cache := t.TempDir()
	mk := func(repo, tag string) string {
		d := cacheDir(repo, tag, cache)
		os.MkdirAll(d, 0o755)
		day := time.Now().Add(-24 * time.Hour)
		os.Chtimes(d, day, day)
		return d
	}
	for _, tag := range []string{"v1.2.0", "v1.9.0", "v1.10.0", "v1.11.0", "v2.0.0", "dev"} {
		mk("repo-a", tag)
	}
	other := mk("repo-b", "v0.0.1")
	// An older release is placed: it stays, with the newest two others.
	if w := Prune("repo-a", cache, cacheDir("repo-a", "v1.9.0", cache), 3); len(w) != 0 {
		t.Fatalf("warnings: %v", w)
	}
	for tag, want := range map[string]bool{"v2.0.0": true, "v1.11.0": true, "v1.9.0": true, "v1.10.0": false, "v1.2.0": false, "dev": true} {
		if _, err := os.Stat(cacheDir("repo-a", tag, cache)); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", tag, err == nil, want)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("another repository's release was removed")
	}
}

func TestPruneKeepsARecentlyUsedReleaseAndAReleaseItCannotRenameAway(t *testing.T) {
	cache := t.TempDir()
	var dirs []string
	for _, tag := range []string{"v1.0.0", "v1.1.0", "v1.2.0", "v1.3.0", "v1.4.0"} {
		d := cacheDir("repo-a", tag, cache)
		os.MkdirAll(d, 0o755)
		day := time.Now().Add(-24 * time.Hour)
		os.Chtimes(d, day, day)
		dirs = append(dirs, d)
	}
	touch(dirs[0]) // v1.0.0 was used a moment ago: it survives although it is the oldest
	refused := dirs[1]
	renameDir = func(from, to string) error {
		if from == refused {
			return os.ErrPermission
		}
		return os.Rename(from, to)
	}
	defer func() { renameDir = os.Rename }()
	w := Prune("repo-a", cache, dirs[4], 3)
	if len(w) != 1 || !strings.Contains(w[0], "v1.1.0") {
		t.Errorf("warnings = %v, want one naming the refused release", w)
	}
	for i, want := range []bool{true, true, false, true, true} {
		if _, err := os.Stat(dirs[i]); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", filepath.Base(dirs[i]), err == nil, want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(cache, ".fetch-trash-*")); len(left) != 0 {
		t.Errorf("trash left behind: %v", left)
	}
}

// A package released before the `fomo` key carries its list under `pi`; the `fomo` key wins where both are there.
func TestReadLayoutTakesFomoKeyThenPiKey(t *testing.T) {
	const fomo = `"fomo":{"skills":["./skills/new"],"agents":["./new-agents"]}`
	const pi = `"pi":{"skills":["./skills/old"],"subagents":{"agents":["./old-agents"]}}`
	for name, c := range map[string]struct{ json, skill, agents string }{
		"fomo key":        {"{" + fomo + "}", "./skills/new", "./new-agents"},
		"pi key only":     {"{" + pi + "}", "./skills/old", "./old-agents"},
		"both: fomo wins": {"{" + pi + "," + fomo + "}", "./skills/new", "./new-agents"},
		"fomo key, no pi": {"{" + fomo + `,"name":"x"}`, "./skills/new", "./new-agents"},
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "package.json"), []byte(c.json), 0o644)
		l, err := ReadLayout(dir)
		if err != nil || len(l.Skills) != 1 || l.Skills[0] != c.skill || len(l.AgentDirs) != 1 || l.AgentDirs[0] != c.agents {
			t.Errorf("%s: %+v, %v; want %s and %s", name, l, err, c.skill, c.agents)
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"fomo":{"skills":["a"]}}`), 0o644)
	if _, err := ReadLayout(dir); err == nil {
		t.Error("a fomo key with no agents was accepted")
	}
}

// A present `fomo` key is the layout, null included: it never falls back to `pi`, and an unused `pi` value is not decoded.
func TestReadLayoutPresentFomoKeyNeverFallsBackAndLeavesPiUndecoded(t *testing.T) {
	write := func(manifest string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if l, err := ReadLayout(write(`{"fomo":null,"pi":{"skills":["./skills/old"],"subagents":{"agents":["./agents"]}}}`)); err == nil || !strings.Contains(err.Error(), "names no skills") {
		t.Errorf("a null fomo key fell back to pi: %+v, %v", l, err)
	}
	if _, err := ReadLayout(write(`{"fomo":{"skills":["./skills/new"],"agents":["./agents"]},"pi":{"skills":false}}`)); err != nil {
		t.Errorf("an unused pi value blocked the fomo layout: %v", err)
	}
}

// A host's newest release is its own file's version or range when it has one, else the highest in the Factory's range
// on main; v2.0.0 is out of that range until a reviewed change to the range file allows it.
func TestHighestIsTheHostsOwnRangeElseTheFactorys(t *testing.T) {
	pkg := map[string]string{"package.json": `{"pi":{}}`}
	repo := agentpkgtest.NewRepo(t,
		agentpkgtest.Commit{Tag: "v1.0.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v1.4.0", Files: pkg},
		agentpkgtest.Commit{Tag: "v2.0.0", Files: map[string]string{"package.json": pkg["package.json"], "factory-range.toml": "package = \"^1.0.0\"\n"}})
	dir := t.TempDir()
	own := filepath.Join(dir, "host.toml")
	for name, c := range map[string]struct{ host, want string }{
		"no host file":       {"", "v1.4.0"},
		"a file without one": {"# a Factory host\n", "v1.4.0"},
		"its own range":      {"package = \"^2.0.0\"\n", "v2.0.0"},
		"its own version":    {"package = \"v1.0.0\"\n", "v1.0.0"},
	} {
		os.Remove(own)
		if c.host != "" {
			os.WriteFile(own, []byte(c.host), 0o644)
		}
		if got, err := Highest(repo, []string{own}); err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
	os.WriteFile(own, []byte("package = \"^9.0.0\"\n"), 0o644)
	if got, err := Highest(repo, []string{own}); err == nil {
		t.Errorf("a range nothing meets gave %q", got)
	}
}
