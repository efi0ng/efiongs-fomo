package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// pinnedSetup is a project whose package release carries a tools pin naming a `fomo` for this machine: the served
// bytes have the pin's sha256, or another when wrongBytes is set (a download that is not what the release says).
func pinnedSetup(t *testing.T, served, pinned []byte) setup {
	t.Helper()
	key, _ := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	name := "fomo-" + key
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/download/v0.1.0/"+name {
			w.Write(served)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	pin := fmt.Sprintf(`{"suite":"v0.1.0","tools":{"fomo":{"version":"0.0.0","files":{%q:{"name":%q,"sha256":%q}}}}}`, key, name, sum(pinned))
	files := release(map[string]string{
		"package.json":                                        `{"pi":{"skills":["./skills/efiongs-fomo-map","./skills/s-linear"],"extensions":["./skills/s-linear/pi-extension/deny.ts"],"subagents":{"agents":["./agents"]}}}`,
		"skills/s-map/SKILL.md":                               "",
		"skills/s-map/scripts/tools.py":                       "",
		"skills/efiongs-fomo-map/SKILL.md":                    "map",
		"skills/efiongs-fomo-map/scripts/tools-manifest.json": pin,
	})
	s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: files})
	gitProject(t, s)
	s.e.launcher = launcherEnv{
		src:   launcher.Source{Releases: srv.URL, Fetch: launcher.HTTPFetch},
		cache: t.TempDir(), goos: runtime.GOOS, goarch: runtime.GOARCH,
	}
	return s
}

func (s setup) launcherFile() string {
	return filepath.Join(s.project, launcher.BinDir, launcher.Name(runtime.GOOS))
}

// Claim 6: install places .fomo-bin/fomo for the machine with the pin's sha256, beside .fomo and out of git, and a
// second install leaves it as it is. Claim 1 (install side): bytes that are not the pin's are refused and nothing is placed.
func TestInstallPlacesTheLauncherBesideFomoWithThePinsShaAndRefusesOtherBytes(t *testing.T) {
	good := []byte("the pinned launcher")
	s := pinnedSetup(t, good, good)
	out, errs, code := s.run("install")
	if code != 0 || !strings.Contains(out, "placed "+s.launcherFile()) {
		t.Fatalf("install: exit %d\n%s%s", code, out, errs)
	}
	if got, _ := os.ReadFile(s.launcherFile()); string(got) != string(good) {
		t.Errorf(".fomo-bin/fomo holds %q, want the pinned bytes", got)
	}
	if info, _ := os.Stat(s.launcherFile()); runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Errorf(".fomo-bin/fomo is not executable: %v", info.Mode())
	}
	if status := gitIn(t, s.project, "status", "--porcelain"); status != "" {
		t.Errorf("git sees the launcher or .fomo:\n%s", status)
	}
	if out, _, code := s.run("install"); code != 0 || !strings.Contains(out, "unchanged: "+s.launcherFile()) {
		t.Errorf("second install: exit %d\n%s", code, out)
	}

	bad := pinnedSetup(t, []byte("not what the release says"), good)
	if out, errs, code := bad.run("install"); code != exitFailed || !strings.Contains(errs, "refused") {
		t.Errorf("wrong bytes: exit %d, want 3 and a refusal\n%s%s", code, out, errs)
	}
	if _, err := os.Stat(bad.launcherFile()); err == nil {
		t.Error("a launcher whose sha256 is not the pin's was placed")
	}
}

// A package whose pin has no fomo yet is installed all the same, with a note, and no launcher.
func TestInstallWithAPinThatHasNoFomoPlacesNoLauncher(t *testing.T) {
	s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	out, errs, code := s.run("install")
	if code != 0 || !strings.Contains(out, launcher.BinDir+" not placed") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(s.project, launcher.BinDir)); err == nil {
		t.Error(".fomo-bin was made without a fomo to place")
	}
}

// Claim 5: a git hook's GIT_DIR, GIT_INDEX_FILE and GIT_WORK_TREE are cleared before anything runs git, so an install
// from a hook acts on the project it names and not on the hook's repository.
func TestGitVariablesOfAHookAreClearedSoInstallActsOnTheProject(t *testing.T) {
	s := placedProject(t, "[agents]\npackage = \"1.0.0\"\n")
	hook := t.TempDir()
	gitIn(t, hook, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(hook, ".git"))
	t.Setenv("GIT_WORK_TREE", hook)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(hook, ".git", "index"))

	e := environment() // what main starts from
	for _, name := range gitVariables {
		if v, set := os.LookupEnv(name); set {
			t.Errorf("%s is still set to %q", name, v)
		}
	}
	// The test's own places: this machine may have a Factory host file, which would refuse the made-up release.
	e.cwd, e.cache, e.lister, e.home, e.hostFiles = s.project, s.e.cache, s.e.lister, s.home, s.e.hostFiles
	s.e = e
	if out, errs, code := s.run("install"); code != 0 {
		t.Fatalf("install: exit %d\n%s%s", code, out, errs)
	}
	if got := exclusionsOf(t, s.project); !strings.Contains(got, "/.fomo\n") {
		t.Errorf("the project's exclude file lacks /.fomo:\n%s", got)
	}
	if got := exclusionsOf(t, hook); strings.Contains(got, ".fomo") {
		t.Errorf("the hook's repository was written:\n%s", got)
	}
}

func exclusionsOf(t *testing.T, dir string) string {
	t.Helper()
	path := strings.TrimSpace(gitIn(t, dir, "rev-parse", "--git-path", "info/exclude"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	data, _ := os.ReadFile(path)
	return string(data)
}
