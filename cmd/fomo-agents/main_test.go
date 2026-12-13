package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
)

const manifest = `{"pi":{"skills":["./skills/s-map","./skills/s-linear"],"extensions":["./skills/s-linear/pi-extension/deny.ts"],"subagents":{"agents":["./agents"]}}}`

func release(extra map[string]string) map[string]string {
	files := map[string]string{
		"package.json":                         manifest,
		"skills/s-map/SKILL.md":                "map",
		"skills/s-map/scripts/tools.py":        "launcher",
		"skills/s-linear/SKILL.md":             "linear",
		"skills/s-linear/pi-extension/deny.ts": "export {}",
		"skills/s-optional/SKILL.md":           "not in the manifest",
		"agents/x-reader.md":                   "---\nname: x-reader\ndescription: r\nmode: subagent\npermission:\n  edit: deny\n---\nBody\n",
		"agents/x-writer.md":                   "---\nname: x-writer\ndescription: w\nmode: subagent\npermission:\n  edit: allow\n---\nBody\n",
	}
	for k, v := range extra {
		if v == "" {
			delete(files, k)
		} else {
			files[k] = v
		}
	}
	return files
}

type setup struct {
	repo, project, home string
	e                   env
}

func newSetup(t *testing.T, factory string, commits ...agentpkgtest.Commit) setup {
	t.Helper()
	s := setup{repo: agentpkgtest.NewRepo(t, commits...), project: t.TempDir(), home: t.TempDir()}
	s.e = env{cwd: s.project, home: s.home, cache: t.TempDir(), lister: func(h string) ([]string, error) {
		return []string{"openai/good"}, nil
	}}
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte(factory), 0o644)
	return s
}

func (s setup) run(args ...string) (string, string, int) {
	var out, errs bytes.Buffer
	code := run(append(args, "--repo", s.repo), &out, &errs, s.e)
	return out.String(), errs.String(), code
}

func (s setup) file(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{s.home}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (s setup) exists(parts ...string) bool {
	_, err := os.Stat(filepath.Join(append([]string{s.home}, parts...)...))
	return err == nil
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

const config = `linear_team = "X"
[agents.claude]
model = "opus"
[agents.opencode]
model = "openai/good"
[agents.opencode.models]
x-reader = "openai/bad"
x-nobody = "openai/good"
[agents.pi.models]
x-writer = "openai/good"
`

func TestInstallPlacesForEveryHarnessAndLeavesTheProjectAlone(t *testing.T) {
	s := newSetup(t, config, agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)}, agentpkgtest.Commit{Tag: "v1.1.0", Files: release(nil)})
	os.MkdirAll(filepath.Join(s.project, ".claude", "agents"), 0o755)
	os.WriteFile(filepath.Join(s.project, ".claude", "agents", "x-reader.md"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(s.project, ".claude", "settings.json"), []byte(`{"model":"sonnet"}`), 0o644)
	gitIn(t, s.project, "init", "-q")
	gitIn(t, s.project, "add", "-A")
	gitIn(t, s.project, "commit", "-q", "-m", "p")
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".claude", "settings.json"), []byte(`{"theme":"dark"}`), 0o644)

	out, errs, code := s.run("install")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{"package: v1.1.0 (the latest release", "placed 2 skills and 2 agents (for 3 harnesses)",
		`opencode: agent x-reader: model "openai/bad"`, "default model will be used",
		"claude: the project defines agent x-reader itself", "claude: the project's own settings set model sonnet",
		"models names agent x-nobody"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if got := gitIn(t, s.project, "status", "--porcelain"); got != "" {
		t.Errorf("the project changed:\n%s", got)
	}
	for _, dir := range []string{".claude", ".config/opencode", ".pi/agent"} {
		for _, f := range []string{"skills/s-map/scripts/tools.py", "skills/s-linear/SKILL.md", "agents/x-reader.md", "agents/x-writer.md"} {
			if !s.exists(dir, f) {
				t.Errorf("%s/%s not placed", dir, f)
			}
		}
		if s.exists(dir, "skills/s-optional") {
			t.Errorf("%s got the optional skill", dir)
		}
	}
	if c := s.file(t, ".claude/settings.json"); !strings.Contains(c, `"theme": "dark"`) || !strings.Contains(c, `"model": "opus"`) {
		t.Errorf("claude settings:\n%s", c)
	}
	if strings.Contains(s.file(t, ".claude/agents/x-reader.md"), "\ntools:") ||
		!strings.Contains(s.file(t, ".config/opencode/agents/x-reader.md"), `"git *": allow`) ||
		!strings.Contains(s.file(t, ".pi/agent/agents/x-writer.md"), `model: "openai/good"`) {
		t.Error("an agent was not rendered for its harness")
	}
	// On Windows the path is native and JSON-escaped (`\\`); compare it with forward slashes.
	if p := s.file(t, ".pi/agent/settings.json"); !strings.Contains(strings.ReplaceAll(p, `\\`, "/"), "efiongs-fomo/deny.ts") || strings.Contains(p, "defaultModel") {
		t.Errorf("pi settings need the extension and no default model:\n%s", p)
	}
	if !strings.Contains(s.file(t, ".config/opencode/opencode.json"), `"model": "openai/good"`) {
		t.Error("opencode default model not set")
	}
}

func TestSecondInstallRemovesWhatTheNewPackageLacks(t *testing.T) {
	s := newSetup(t, "[agents]\npackage = \"v1.0.0\"\n",
		agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)},
		agentpkgtest.Commit{Tag: "v1.1.0", Files: release(map[string]string{"agents/x-writer.md": "", "skills/s-linear/SKILL.md": "", "package.json": strings.Replace(manifest, `,"./skills/s-linear"`, "", 1)})})
	if _, errs, code := s.run("install"); code != 0 {
		t.Fatal(errs)
	}
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \"v1.1.0\"\n"), 0o644)
	out, errs, code := s.run("install")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, gone := range [][]string{{".claude", "agents", "x-writer.md"}, {".pi", "agent", "agents", "x-writer.md"}, {".config", "opencode", "skills", "s-linear"}} {
		if s.exists(gone...) {
			t.Errorf("%v was left behind", gone)
		}
	}
	if !s.exists(".claude", "agents", "x-reader.md") || !strings.Contains(out, "removed: ") {
		t.Errorf("what the package still has was removed, or nothing reported:\n%s", out)
	}
}

func TestDroppedModelAndExtensionAreTakenBack(t *testing.T) {
	s := newSetup(t, "[agents]\npackage = \"v1.0.0\"\n[agents.claude]\nmodel = \"opus\"\n[agents.opencode]\nmodel = \"openai/good\"\n",
		agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)},
		agentpkgtest.Commit{Tag: "v1.1.0", Files: release(map[string]string{"package.json": strings.Replace(manifest, `"extensions":["./skills/s-linear/pi-extension/deny.ts"],`, "", 1)})})
	if _, errs, code := s.run("install"); code != 0 {
		t.Fatal(errs)
	}
	// The user changes opencode's model after the install; claude's stays as the tool set it.
	os.WriteFile(filepath.Join(s.home, ".config", "opencode", "opencode.json"), []byte(`{"model": "mine/own"}`), 0o644)
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \"v1.1.0\"\n"), 0o644)
	out, errs, code := s.run("install")
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	if c := s.file(t, ".claude/settings.json"); strings.Contains(c, `"model"`) {
		t.Errorf("claude's default model stayed after factory.toml dropped it:\n%s", c)
	}
	if c := s.file(t, ".config/opencode/opencode.json"); !strings.Contains(c, `"model": "mine/own"`) || !strings.Contains(out, "note: opencode: the default model") {
		t.Errorf("a model the user changed must be left, with a note:\n%s\n%s", c, out)
	}
	if p := s.file(t, ".pi/agent/settings.json"); strings.Contains(p, "deny.ts") {
		t.Errorf("the extension entry stayed after the package dropped it:\n%s", p)
	}
}

func TestOnlyAReleaseIsPlacedUnlessARefIsGiven(t *testing.T) {
	files := release(nil)
	s := newSetup(t, "[agents]\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: files}, agentpkgtest.Commit{Branch: "dev", Files: files})
	for _, pkg := range []string{"main", "dev", "v9.9.9"} {
		os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \""+pkg+"\"\n"), 0o644)
		if out, _, code := s.run("install"); code != 3 || s.exists(".claude") {
			t.Errorf("package %q: exit %d, placed=%v\n%s", pkg, code, s.exists(".claude"), out)
		}
	}
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\n"), 0o644)
	out, _, code := s.run("install", "--ref", "dev")
	if code != 0 || !strings.Contains(out, "warning: placing ref dev, which is not a release") || !s.exists(".claude", "agents", "x-reader.md") {
		t.Errorf("--ref dev: exit %d\n%s", code, out)
	}
}

func TestBrokenUserSettingsAreLeftAsTheyAre(t *testing.T) {
	s := newSetup(t, "[agents.claude]\nmodel = \"opus\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(s.home, ".claude", "settings.json"), []byte("{ not json"), 0o644)
	_, errs, code := s.run("install")
	if code != 3 || !strings.Contains(errs, "left as it is") || s.file(t, ".claude/settings.json") != "{ not json" {
		t.Errorf("exit %d: %s", code, errs)
	}
	if !s.exists(".pi", "agent", "agents", "x-reader.md") {
		t.Error("a broken settings file stopped the rest of the placing")
	}
}
