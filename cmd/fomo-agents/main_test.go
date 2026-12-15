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
	// The tool names the project as git reports it, with symlinks (macOS /var) and short names (Windows RUNNER~1)
	// resolved, so the test's own path is resolved the same way.
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := setup{repo: agentpkgtest.NewRepo(t, commits...), project: project, home: t.TempDir()}
	// The tool reads no home folder; pointing every spelling of it at an empty one lets a test see any write there.
	for _, v := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(v, s.home)
	}
	s.e = env{cwd: s.project, cache: t.TempDir(), lister: func(h string) ([]string, error) {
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

func TestInstallNeedsNoProjectFlagPlacesAPluginAndWritesNothingInTheHome(t *testing.T) {
	s := newSetup(t, "[agents.claude]\nmodel = \"opus\"\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)})
	gitIn(t, s.project, "init", "-q")
	for _, args := range [][]string{{"install"}, {"install", "--project"}} {
		out, errs, code := s.run(args...)
		if code != 0 || !strings.Contains(out, " 2 skills and 2 agents in ") {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, errs)
		}
	}
	if !strings.Contains(s.fomoFile(t, ".claude-plugin", "plugin.json"), `"name": "fomo"`) || pathExists(s.fomo(".claude-plugin", "marketplace.json")) {
		t.Error(".fomo needs plugin.json naming fomo and no marketplace.json")
	}
	if entries, _ := os.ReadDir(s.home); len(entries) != 0 {
		t.Errorf("something was written in the user's home: %v", entries)
	}
}

func TestOnlyAReleaseIsPlacedAndARefIsRefused(t *testing.T) {
	files := release(nil)
	s := newSetup(t, "[agents]\n", agentpkgtest.Commit{Tag: "v1.0.0", Files: files}, agentpkgtest.Commit{Branch: "dev", Files: files})
	gitIn(t, s.project, "init", "-q")
	for _, pkg := range []string{"main", "dev", "v9.9.9"} {
		os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\npackage = \""+pkg+"\"\n"), 0o644)
		if out, _, code := s.run("install"); code != exitFailed || pathExists(s.fomo()) {
			t.Errorf("package %q: exit %d, placed=%v\n%s", pkg, code, pathExists(s.fomo()), out)
		}
	}
	os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte("[agents]\n"), 0o644)
	if _, _, code := s.run("install", "--ref", "dev"); code != exitUsage || pathExists(s.fomo()) {
		t.Errorf("--ref dev: exit %d, placed=%v; want exit 2 and nothing placed", code, pathExists(s.fomo()))
	}
}
