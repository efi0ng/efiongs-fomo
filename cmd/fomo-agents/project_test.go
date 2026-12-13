package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
)

// snapshot maps every file under dir to its content, leaving out .fomo and the git folder.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if e.IsDir() && (e.Name() == ".fomo" || e.Name() == ".git") {
			return filepath.SkipDir
		}
		if !e.IsDir() {
			data, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			got[rel] = string(data)
		}
		return nil
	})
	return got
}

func (s setup) fomo(parts ...string) string {
	return filepath.Join(append([]string{s.project, ".fomo"}, parts...)...)
}

func (s setup) fomoFile(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(s.fomo(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func gitProject(t *testing.T, s setup) {
	t.Helper()
	os.MkdirAll(filepath.Join(s.project, ".claude", "agents"), 0o755)
	os.MkdirAll(filepath.Join(s.project, "sub"), 0o755)
	os.WriteFile(filepath.Join(s.project, ".claude", "agents", "x-reader.md"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(s.project, ".claude", "settings.json"), []byte(`{"model":"sonnet"}`), 0o644)
	os.WriteFile(filepath.Join(s.project, "opencode.json"), []byte(`{"skills":["x"]}`), 0o644)
	gitIn(t, s.project, "init", "-q")
	gitIn(t, s.project, "add", "-A")
	gitIn(t, s.project, "commit", "-q", "-m", "p")
}

func TestProjectInstallWritesOnlyFomoAndAnExactCachedVersionNeedsNoNetwork(t *testing.T) {
	s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n[agents.claude]\nmodel = \"opus\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	before := snapshot(t, s.project)

	out, errs, code := s.run("install", "--project")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{"package: v1.0.0\n", "note: claude: the orchestrator model opus is not applied in project mode", "placed 2 skills and 2 agents in "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	after := snapshot(t, s.project)
	if lock, ok := after[".fomo.lock"]; !ok || lock != "" {
		t.Errorf(".fomo.lock = %q, %v; want the empty lock file", lock, ok)
	}
	delete(after, ".fomo.lock")
	for p, text := range after {
		if before[p] != text {
			t.Errorf("%s was written", p)
		}
	}
	if len(after) != len(before) {
		t.Errorf("files appeared outside .fomo and .fomo.lock: %v", after)
	}
	if _, err := os.Stat(filepath.Join(s.e.cache, "locks")); err == nil {
		t.Error("the lock went to the cache folder")
	}
	if got := gitIn(t, s.project, "status", "--porcelain"); got != "" {
		t.Errorf("git sees the placing:\n%s", got)
	}
	if got := s.fomoFile(t, "skills", "s-map", "scripts", "tools.py"); got != "launcher" {
		t.Errorf("launcher = %q", got)
	}
	if s.exists(".fomo-agents") {
		t.Error("project mode wrote the work user's record")
	}

	// The package repository is gone, and the run starts in a subfolder: the exact version is in the cache, and the
	// project is the git top level.
	os.RemoveAll(s.repo)
	s.e.cwd = filepath.Join(s.project, "sub")
	if out, errs, code := s.run("install", "--project"); code != 0 || !strings.Contains(out, "unchanged: 2 skills") || strings.Contains(out, "warning: git") {
		t.Errorf("offline run: exit %d\n%s%s", code, out, errs)
	}
}

func TestProjectRefusesAnUnparsableRequirementBeforeAnyFetch(t *testing.T) {
	for _, pkg := range []string{"main", "latest", "1.x", "^1.2", "v1.0.0-rc.1"} {
		s := newSetup(t, "[agents]\npackage = \""+pkg+"\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
		gitProject(t, s)
		if out, errs, code := s.run("install", "--project"); code != exitFailed || !strings.Contains(errs, "agents.package") {
			t.Errorf("%q: exit %d\n%s%s", pkg, code, out, errs)
		}
		if entries, _ := os.ReadDir(s.e.cache); len(entries) != 0 {
			t.Errorf("%q: something was fetched: %v", pkg, entries)
		}
		if _, err := os.Stat(s.fomo()); err == nil {
			t.Errorf("%q: .fomo was placed", pkg)
		}
	}
}

func TestProjectFailureRuleKeepsAWholeTreeThatMeetsTheRequirement(t *testing.T) {
	factory := func(s setup, pkg string) {
		os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \""+pkg+"\"\n"), 0o644)
	}
	s := newSetup(t, "", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)}, agentpkgtest.Commit{Tag: "v1.1.0", Files: release(map[string]string{"skills/s-map/SKILL.md": "map 1.1"})})
	gitProject(t, s)

	factory(s, "1.0.0")
	s.run("install", "--project")
	factory(s, "^1.0.0")
	if out, _, code := s.run("install", "--project"); code != 0 || !strings.Contains(out, "package: v1.1.0\n") || s.fomoFile(t, "skills", "s-map", "SKILL.md") != "map 1.1" {
		t.Fatalf("a newer release did not replace the tree (exit %d):\n%s", code, out)
	}

	if _, errs, code := s.run("install", "--project"); code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	factory(s, "^2.0.0")
	if out, errs, code := s.run("install", "--project"); code != exitFailed || !strings.Contains(errs, "no package release meets ^2.0.0 (releases: v1.0.0, v1.1.0)") || s.fomoFile(t, "skills", "s-map", "SKILL.md") != "map 1.1" {
		t.Errorf("a range matching nothing: exit %d\n%s%s", code, out, errs)
	}

	factory(s, "^1.0.0")
	repo := s.repo
	s.repo = filepath.Join(t.TempDir(), "gone.git")
	out, errs, code := s.run("install", "--project")
	if code != 0 || !strings.Contains(out, "package: v1.1.0 (kept)") || !strings.Contains(out, "warning: ") || !strings.Contains(out, "which meets the requirement") {
		t.Errorf("offline with a whole tree that meets it: exit %d\n%s%s", code, out, errs)
	}
	factory(s, "^1.2.0")
	if out, errs, code := s.run("install", "--project"); code != exitFailed || s.fomoFile(t, "skills", "s-map", "SKILL.md") != "map 1.1" {
		t.Errorf("offline with a whole tree that does not meet it: exit %d\n%s%s", code, out, errs)
	}
	factory(s, "^1.0.0")
	os.WriteFile(s.fomo("agents", "x-reader.md"), []byte("damaged"), 0o644)
	if out, errs, code := s.run("install", "--project"); code != exitFailed || s.fomoFile(t, "agents", "x-reader.md") != "damaged" {
		t.Errorf("offline with a damaged tree: exit %d\n%s%s", code, out, errs)
	}
	s.repo = repo
	if out, _, code := s.run("install", "--project"); code != 0 || !strings.Contains(s.fomoFile(t, "agents", "x-reader.md"), "name: x-reader") {
		t.Errorf("the damaged tree was not rebuilt (exit %d):\n%s", code, out)
	}
	os.RemoveAll(s.fomo())
	s.repo = filepath.Join(t.TempDir(), "gone.git")
	if _, _, code := s.run("install", "--project"); code != exitFailed {
		t.Errorf("offline with no tree: exit %d", code)
	}
}

func TestCheckProjectWarnsWithExitZeroAndWritesNothing(t *testing.T) {
	s := newSetup(t, "[agents]\n")
	gitProject(t, s) // no pointers; it has a project agent but no .fomo
	before := snapshot(t, s.project)
	out, errs, code := s.run("check", "--project")
	if code != 0 || errs != "" || !strings.Contains(out, "warning: .claude/settings.json: enabledPlugins must hold") || !strings.Contains(out, "warning: .pi/settings.json: skills must hold") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	after := snapshot(t, s.project)
	if len(after) != len(before) || pathExists(s.fomo()) || gitIn(t, s.project, "status", "--porcelain") != "" {
		t.Errorf("check wrote in the project: %v", after)
	}
	for p, text := range before {
		if after[p] != text {
			t.Errorf("%s changed", p)
		}
	}
	if _, errs, code := s.run("check", "--project", "a", "b"); code != exitUsage {
		t.Errorf("two folders: exit %d %s", code, errs)
	}
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestProjectPlacingErrorsFailWithTheTreeAsItWasAndTheRootIsOneSpelling(t *testing.T) {
	s := newSetup(t, "[agents]\npackage = \"1.0.0\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	if _, errs, code := s.run("install", "--project"); code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	before := s.fomoFile(t, "placed.json")

	// A skill the config asks for and the package lacks is a configuration error, not a reason to keep the old tree.
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \"1.0.0\"\noptional = [\"s-missing\"]\n"), 0o644)
	if out, errs, code := s.run("install", "--project"); code != exitFailed || !strings.Contains(errs, "s-missing") || strings.Contains(out, "(kept)") || s.fomoFile(t, "placed.json") != before {
		t.Errorf("a missing optional skill: exit %d\n%s%s", code, out, errs)
	}

	// A subfolder of the repository is refused; a symlink to the top level is the same project, with the real path in
	// the launcher.
	if _, errs, code := s.runIn("install", "--project", filepath.Join(s.project, "sub")); code != exitUsage || !strings.Contains(errs, "top level") {
		t.Errorf("a subfolder: exit %d %s", code, errs)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(s.project, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \"1.0.0\"\n"), 0o644)
	if out, errs, code := s.runIn("install", "--project", link); code != 0 || !strings.Contains(out, "unchanged:") || strings.Contains(s.fomoFile(t, "opencode", "agents.json"), link) {
		t.Errorf("a symlinked path: exit %d\n%s%s", code, out, errs)
	}
}

// runIn runs with the folder last, where flags no longer parse.
func (s setup) runIn(args ...string) (string, string, int) {
	var out, errs bytes.Buffer
	n := len(args) - 1
	code := run(append(append(append([]string{}, args[:n]...), "--repo", s.repo), args[n]), &out, &errs, s.e)
	return out.String(), errs.String(), code
}

const modelConfig = `[agents]
package = "1.0.0"
[agents.claude]
model = "opus"
[agents.opencode]
model = "openai/good"
[agents.pi]
model = "openai/good"
`

func TestUserSettingsWritesOnlyTheModelsAndASecondRunWritesNothing(t *testing.T) {
	s := newSetup(t, modelConfig, agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".claude", "settings.json"), []byte(`{"theme":"dark"}`), 0o644)

	out, errs, code := s.run("install", "--project", "--user-settings")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{"note: claude: set the default model opus in ", "note: pi: set the default model openai/good in ",
		"note: claude: the project's own settings set model sonnet", "placed 2 skills"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "is not applied in project mode") {
		t.Errorf("a note says the model is not applied:\n%s", out)
	}
	if c := s.file(t, ".claude/settings.json"); !strings.Contains(c, `"theme": "dark"`) || !strings.Contains(c, `"model": "opus"`) {
		t.Errorf("claude settings:\n%s", c)
	}
	if !strings.Contains(s.file(t, ".config/opencode/opencode.json"), `"model": "openai/good"`) || !strings.Contains(s.file(t, ".pi/agent/settings.json"), `"defaultModel": "openai/good"`) {
		t.Error("opencode or pi default model not set")
	}
	if s.exists(".claude", "skills") || s.exists(".pi", "agent", "skills") || strings.Contains(s.file(t, ".pi/agent/settings.json"), "extensions") {
		t.Error("more than the model was written into the user's folders")
	}
	if got := gitIn(t, s.project, "status", "--porcelain"); got != "" {
		t.Errorf("the project changed:\n%s", got)
	}
	files := []string{".claude/settings.json", ".config/opencode/opencode.json", ".pi/agent/settings.json"}
	before := make([]string, len(files))
	for i, f := range files {
		before[i] = s.file(t, f)
	}
	out, errs, code = s.run("install", "--project", "--user-settings")
	if code != 0 || strings.Contains(out, "set the default model") {
		t.Errorf("second run: exit %d\n%s%s", code, out, errs)
	}
	for i, f := range files {
		if s.file(t, f) != before[i] {
			t.Errorf("%s changed on the second run", f)
		}
	}
}

func TestUserSettingsAreNotWrittenWhenPlacingFails(t *testing.T) {
	s := newSetup(t, strings.Replace(modelConfig, "[agents]\n", "[agents]\noptional = [\"s-missing\"]\n", 1), agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	out, errs, code := s.run("install", "--project", "--user-settings")
	if code != exitFailed || !strings.Contains(errs, "s-missing") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, f := range []string{".claude", ".config", ".pi"} {
		if s.exists(f) {
			t.Errorf("%s was written although placing failed", f)
		}
	}
}

func TestUserSettingsRefusesAnInvalidFileAndStillPlacesTheRest(t *testing.T) {
	s := newSetup(t, modelConfig, agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	os.MkdirAll(filepath.Join(s.home, ".pi", "agent"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".pi", "agent", "settings.json"), []byte(`{"broken":`), 0o644)

	_, errs, code := s.run("install", "--project", "--user-settings")
	if code != 3 || !strings.Contains(errs, "is not valid JSON, left as it is") {
		t.Fatalf("exit %d\n%s", code, errs)
	}
	if s.file(t, ".pi/agent/settings.json") != `{"broken":` || !strings.Contains(s.file(t, ".claude/settings.json"), `"model": "opus"`) || !fileExists(s.fomo("skills")) {
		t.Error("the invalid file changed, or the other models or .fomo were not placed")
	}
}

func TestWithoutUserSettingsNoUserFileIsTouchedAndTheFlagNeedsProject(t *testing.T) {
	s := newSetup(t, modelConfig, agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitProject(t, s)
	out, errs, code := s.run("install", "--project")
	if code != 0 || !strings.Contains(out, "--user-settings") || s.exists(".claude") || s.exists(".config") || s.exists(".pi") {
		t.Errorf("exit %d, a user file exists or the note lacks the flag\n%s%s", code, out, errs)
	}
	if _, _, code := s.run("install", "--user-settings"); code != 2 {
		t.Errorf("--user-settings outside --project: exit %d, want 2", code)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
