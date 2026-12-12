package agentrender

import (
	"strings"
	"testing"
)

const readOnly = "---\nname: x-checker\ndescription: \"d: with colon\"\nmode: subagent\npermission:\n  edit: deny\ndisallowedTools: Edit, Write\n---\n\nBody\n"
const writer = "---\nname: x-exec\ndescription: d\nmode: subagent\npermission:\n  edit: allow\n---\nBody\n"

func TestRenderPerHarness(t *testing.T) {
	got, err := Render(writer, Options{Harness: "claude"})
	if err != nil || got != writer {
		t.Errorf("no model must leave the file as shipped: %v\n%s", err, got)
	}
	got, _ = Render(writer, Options{Harness: "opencode", Model: "openai/gpt-6"})
	if !strings.Contains(got, "\nmodel: \"openai/gpt-6\"\n---\nBody") || strings.Contains(got, "bash") {
		t.Errorf("model must be quoted, and a writing agent gets no bash limit:\n%s", got)
	}
	got, _ = Render(readOnly, Options{Harness: "claude", Model: "sonnet"})
	if got != strings.Replace(readOnly, "---\n\nBody", "model: sonnet\n---\n\nBody", 1) || strings.Contains(got, "\ntools:") {
		t.Errorf("claude read-only adds only the model (a tools line would leave out the Skill tool):\n%s", got)
	}
	got, _ = Render(readOnly, Options{Harness: "opencode", Model: "a:b/c", MapLauncher: "/h/skills/m/scripts/tools.py"})
	for _, want := range []string{"  edit: deny\n  bash:\n    \"*\": deny\n", `"git *": allow`, `"python /h/skills/m/scripts/tools.py run map-check lookup *": allow`, `model: "a:b/c"`, "disallowedTools"} {
		if !strings.Contains(got, want) {
			t.Errorf("opencode read-only lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "tools: Read") {
		t.Error("no harness gets a tools line")
	}
	got, _ = Render(readOnly, Options{Harness: "pi", Model: "m"})
	if got != strings.Replace(readOnly, "---\n\nBody", "model: m\n---\n\nBody", 1) {
		t.Errorf("pi adds only the model:\n%s", got)
	}
}
