package agentproject

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodOpenCode = `{"skills":["./.fomo/skills"],"plugins":["./.fomo/opencode/plugin"]}`
const goodPI = `{"skills":["../.fomo/skills"],"subagents":{"agentScanDirs":[".fomo/pi/agents"]},"extensions":["../.fomo/skills/efiongs-fomo-linear/pi-extension/deny-paths.ts"]}`

func put(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cleanProject(t *testing.T) string {
	root := t.TempDir()
	put(t, root, "opencode.json", goodOpenCode)
	put(t, root, ".pi/settings.json", goodPI)
	put(t, root, ".fomo/skills/s-map/SKILL.md", "map")
	put(t, root, ".fomo/agents/x-reader.md", "agent")
	return root
}

func TestCheckProjectNamesEachMissingOrWrongPointerAndStaysQuietWhenClean(t *testing.T) {
	root := cleanProject(t)
	put(t, root, "opencode.json", `{"skills":["./.fomo/skill"],"plugins":["./.fomo/opencode/plugin","./mine"]}`) // wrong value; extra entry is fine
	os.Remove(filepath.Join(root, ".pi", "settings.json"))
	got := strings.Join(CheckProject(root), "\n")
	for _, want := range []string{
		"warning: opencode.json: skills must hold",
		"warning: .pi/settings.json: skills must hold", "warning: .pi/settings.json: subagents.agentScanDirs must hold", "warning: .pi/settings.json: extensions must hold",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "opencode.json: plugins") || len(CheckProject(root)) != 4 {
		t.Errorf("warnings differ from the four expected:\n%s", got)
	}

	// An invalid file is one warning, not a crash, and its pointers are not reported as missing.
	put(t, root, "opencode.json", `{not json`)
	got = strings.Join(CheckProject(root), "\n")
	if !strings.Contains(got, "warning: opencode.json is not a valid JSON object") || strings.Contains(got, "opencode.json: ") {
		t.Errorf("invalid JSON:\n%s", got)
	}

	// A project with no pointer file names the five OpenCode and PI pointers, and none for Claude Code.
	bare := t.TempDir()
	got = strings.Join(CheckProject(bare), "\n")
	if n := len(CheckProject(bare)); n != 5 || strings.Contains(got, ".claude") {
		t.Errorf("want the five OpenCode and PI pointers only, got %d:\n%s", n, got)
	}

	if clean := CheckProject(cleanProject(t)); len(clean) != 0 {
		t.Errorf("a clean project warns: %v", clean)
	}
}

func TestCheckProjectWarnsWhileTheOldClaudeCodePluginSourceIsTracked(t *testing.T) {
	for _, c := range []struct{ file, text, want string }{
		{".claude/settings.json", `{"extraKnownMarketplaces":{"fomo":{"source":{"source":"directory","path":"./.fomo"}}}}`, "extraKnownMarketplaces.fomo"},
		{".claude/settings.json", `{"enabledPlugins":{"other@x":true,"fomo@fomo":true}}`, `enabledPlugins["fomo@fomo"]`},
		{".claude/settings.local.json", `{"enabledPlugins":{"fomo@fomo":false}}`, `enabledPlugins["fomo@fomo"]`},
		{".claude/settings.local.json", `{"extraKnownMarketplaces":{"fomo":{}}}`, "extraKnownMarketplaces.fomo"},
	} {
		root := cleanProject(t)
		put(t, root, c.file, c.text)
		if w := CheckProject(root); len(w) != 1 || !strings.Contains(w[0], c.file+": "+c.want+" is the old Claude Code plugin source") {
			t.Errorf("%s %s: %v", c.file, c.want, w)
		}
	}
	root := cleanProject(t)
	put(t, root, ".claude/settings.json", `{"model":"opus","enabledPlugins":{"other@x":true},"extraKnownMarketplaces":{"other":{}}}`)
	if w := CheckProject(root); len(w) != 0 {
		t.Errorf("another plugin source warned: %v", w)
	}
}

func TestCheckProjectNamesProjectSkillsAndAgentsThatShadowFomo(t *testing.T) {
	root := cleanProject(t)
	put(t, root, ".agents/skills/s-map/SKILL.md", "mine")
	put(t, root, ".opencode/skills/own/SKILL.md", "not a clash")
	put(t, root, ".claude/agents/x-reader.md", "mine")
	put(t, root, ".pi/agents/x-reader.md", "mine")
	put(t, root, ".opencode/opencode.json", `{"agent":{"x-reader":{}}}`)
	got := strings.Join(CheckProject(root), "\n")
	for _, want := range []string{".agents/skills/s-map has the name of the skill s-map", ".claude/agents/x-reader.md has the name of the agent x-reader", ".pi/agents/x-reader.md has", ".opencode/opencode.json agent.x-reader has"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "own") || strings.Count(got, "\n") != 3 {
		t.Errorf("unexpected warnings:\n%s", got)
	}
}

func TestCheckProjectReadsACommentedOpenCodeJsoncAndSeesItsAgents(t *testing.T) {
	root := cleanProject(t)
	os.Remove(filepath.Join(root, "opencode.json"))
	put(t, root, "opencode.jsonc", `{
  // the pointers
  "skills": ["./.fomo/skills"], /* block */
  "plugins": ["./.fomo/opencode/plugin",],
  "agent": {"x-reader": {"description": "a // not a comment, nor /* this */ \" quote"},},
}`)
	got := CheckProject(root)
	if len(got) != 1 || !strings.Contains(got[0], "opencode.jsonc agent.x-reader has the name of the agent x-reader") {
		t.Errorf("want only the shadow warning, got %v", got)
	}
	if text := string(stripJSONC([]byte(`{"a":"x // y /* z */ \\","b":[1,],} // c`))); text != `{"a":"x // y /* z */ \\","b":[1]}`+" \n" {
		t.Errorf("strip = %q", text)
	}
}
