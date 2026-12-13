package agentproject

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodClaude = `{"extraKnownMarketplaces":{"fomo":{"source":{"source":"directory","path":"./.fomo"}}},"enabledPlugins":{"fomo@fomo":true},"env":{"CLAUDE_CODE_SYNC_PLUGIN_INSTALL":"1"}}`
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
	put(t, root, ".claude/settings.json", goodClaude)
	put(t, root, "opencode.json", goodOpenCode)
	put(t, root, ".pi/settings.json", goodPI)
	put(t, root, ".fomo/skills/s-map/SKILL.md", "map")
	put(t, root, ".fomo/agents/x-reader.md", "agent")
	return root
}

func TestCheckProjectNamesEachMissingOrWrongPointerAndStaysQuietWhenClean(t *testing.T) {
	root := cleanProject(t)
	put(t, root, ".claude/settings.json", `{"model":"opus","enabledPlugins":{"other@x":true}}`)                  // others stay, ours missing
	put(t, root, "opencode.json", `{"skills":["./.fomo/skill"],"plugins":["./.fomo/opencode/plugin","./mine"]}`) // wrong value; extra entry is fine
	os.Remove(filepath.Join(root, ".pi", "settings.json"))
	got := strings.Join(CheckProject(root), "\n")
	for _, want := range []string{
		"warning: .claude/settings.json: extraKnownMarketplaces.fomo must hold",
		"warning: .claude/settings.json: enabledPlugins must hold",
		"warning: .claude/settings.json: env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL must hold",
		"warning: opencode.json: skills must hold",
		"warning: .pi/settings.json: skills must hold", "warning: .pi/settings.json: subagents.agentScanDirs must hold", "warning: .pi/settings.json: extensions must hold",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "opencode.json: plugins") || len(CheckProject(root)) != 7 {
		t.Errorf("warnings differ from the seven expected:\n%s", got)
	}

	// An invalid file is one warning, not a crash, and its pointers are not reported as missing.
	put(t, root, ".claude/settings.json", `{not json`)
	got = strings.Join(CheckProject(root), "\n")
	if !strings.Contains(got, "warning: .claude/settings.json is not a valid JSON object") || strings.Contains(got, ".claude/settings.json: ") {
		t.Errorf("invalid JSON:\n%s", got)
	}

	// A different value counts as missing.
	other := cleanProject(t)
	put(t, other, ".claude/settings.json", strings.Replace(goodClaude, `"1"`, `"0"`, 1))
	if w := CheckProject(other); len(w) != 1 || !strings.Contains(w[0], "env.CLAUDE_CODE_SYNC_PLUGIN_INSTALL must hold") {
		t.Errorf("env 0: %v", w)
	}

	if clean := CheckProject(cleanProject(t)); len(clean) != 0 {
		t.Errorf("a clean project warns: %v", clean)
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
