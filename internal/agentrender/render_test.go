package agentrender

import (
	"encoding/json"
	"strings"
	"testing"
)

const readOnly = "---\nname: x-checker\ndescription: \"d: with colon\"\nmode: subagent\npermission:\n  edit: deny\ndisallowedTools: Edit, Write\n---\n\nBody\n"
const writer = "---\nname: x-exec\ndescription: d\nmode: subagent\npermission:\n  edit: allow\n---\nBody\n"

func TestRenderPerHarness(t *testing.T) {
	got, err := Render(writer, Options{})
	if err != nil || got != writer {
		t.Errorf("no model must leave the file as shipped: %v\n%s", err, got)
	}
	got, _ = Render(writer, Options{Model: "openai/gpt-6"})
	if !strings.Contains(got, "\nmodel: \"openai/gpt-6\"\n---\nBody") || strings.Contains(got, "bash") {
		t.Errorf("model must be quoted, and a writing agent gets no bash limit:\n%s", got)
	}
	got, _ = Render(readOnly, Options{Model: "sonnet"})
	if got != strings.Replace(readOnly, "---\n\nBody", "model: sonnet\n---\n\nBody", 1) || strings.Contains(got, "\ntools:") {
		t.Errorf("claude read-only adds only the model (a tools line would leave out the Skill tool):\n%s", got)
	}
	got, _ = Render(readOnly, Options{Model: "a:b/c"})
	if !strings.Contains(got, `model: "a:b/c"`) || !strings.Contains(got, "disallowedTools") || strings.Contains(got, "bash") || strings.Contains(got, "tools: Read") {
		t.Errorf("a harness gets the model only; OpenCode's limits come from RenderOpenCode:\n%s", got)
	}
	got, _ = Render(readOnly, Options{Model: "m"})
	if got != strings.Replace(readOnly, "---\n\nBody", "model: m\n---\n\nBody", 1) {
		t.Errorf("pi adds only the model:\n%s", got)
	}
}

func TestRenderOpenCodeIsOpenCodesOwnForm(t *testing.T) {
	a, err := RenderOpenCode(readOnly, Options{Model: "openai/gpt-6"}, ".fomo/skills/map/scripts/tools.py")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "x-checker" || a.Description != "d: with colon" || a.Mode != "subagent" || a.System != "Body" {
		t.Errorf("header read wrong: %+v", a)
	}
	if a.Model == nil || a.Model.ProviderID != "openai" || a.Model.ID != "gpt-6" {
		t.Errorf("model must be provider and id: %+v", a.Model)
	}
	want := []OpenCodePermission{{"edit", "*", "deny"}, {"bash", "*", "deny"}, {"bash", "git *", "allow"}}
	for i, p := range want {
		if a.Permissions[i] != p {
			t.Errorf("permission %d = %+v, want %+v (a later rule wins, so the deny-all comes first)", i, a.Permissions[i], p)
		}
	}
	last := a.Permissions[len(a.Permissions)-1]
	if last.Resource != "python3 .fomo/skills/map/scripts/tools.py run map-check lookup *" || last.Effect != "allow" {
		t.Errorf("the map lookup is not allowed: %+v", last)
	}
	data, _ := json.Marshal(a)
	for _, key := range []string{"inheritSkills", "disallowedTools"} {
		if strings.Contains(string(data), key) {
			t.Errorf("the Claude-only key %s reached the OpenCode form", key)
		}
	}
	if w, _ := RenderOpenCode(writer, Options{}); len(w.Permissions) != 1 || w.Model != nil {
		t.Errorf("a writing agent gets only its own permission and the default model: %+v", w)
	}
	if _, err := RenderOpenCode(writer, Options{Model: "gpt-6"}); err == nil {
		t.Error("a model that is not provider/model was accepted")
	}
}

// OpenCode reads a thinking level only as the model's variant: ":high" left in the id is an unknown model, which the
// agent silently answers with the default one.
func TestRenderOpenCodeWritesALevelAsAVariant(t *testing.T) {
	for model, want := range map[string]OpenCodeModel{
		"openai/gpt-6:high": {ProviderID: "openai", ID: "gpt-6", Variant: "high"},
		"or/x:free":         {ProviderID: "or", ID: "x:free"},
		"openai/gpt-6":      {ProviderID: "openai", ID: "gpt-6"},
	} {
		a, err := RenderOpenCode(writer, Options{Model: model})
		if err != nil || a.Model == nil || *a.Model != want {
			t.Errorf("%s: got %+v (%v), want %+v", model, a.Model, err, want)
		}
	}
}
