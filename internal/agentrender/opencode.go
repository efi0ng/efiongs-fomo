package agentrender

import (
	"fmt"
	"strings"
)

// OpenCodeAgent is one agent in OpenCode 2's own form, as the plugin fomo-agents places hands it over: the system
// prompt without front matter, the model as provider and id, and a permission list in which a later entry wins. Only
// what OpenCode takes is here: the package's Claude Code keys (inheritSkills, disallowedTools) never reach it.
type OpenCodeAgent struct {
	ID          string               `json:"id"`
	Description string               `json:"description,omitempty"`
	Mode        string               `json:"mode,omitempty"`
	System      string               `json:"system"`
	Model       *OpenCodeModel       `json:"model,omitempty"`
	Permissions []OpenCodePermission `json:"permissions,omitempty"`
}

// OpenCodeModel is a model as OpenCode 2 names it.
type OpenCodeModel struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
	// Variant is the thinking level of a model written provider/model:level. OpenCode reads a level only here (an id
	// with a ":level" suffix is an unknown model, and the agent silently keeps the default one).
	Variant string `json:"variant,omitempty"`
}

// thinkingLevels are the ":level" suffixes a model may carry (agentcheck accepts any suffix; these are the levels the
// harnesses name).
var thinkingLevels = map[string]bool{"off": true, "none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// SplitLevel returns model without a final ":level" and the level. A suffix that is no thinking level stays in the
// model: ids such as "x:free" hold a colon.
func SplitLevel(model string) (base, level string) {
	if i := strings.LastIndex(model, ":"); i >= 0 && thinkingLevels[model[i+1:]] {
		return model[:i], model[i+1:]
	}
	return model, ""
}

// ParseOpenCodeModel reads "provider/model" or "provider/model:level" as OpenCode 2 names a model.
func ParseOpenCodeModel(model string) (OpenCodeModel, error) {
	provider, id, found := strings.Cut(model, "/")
	if !found || provider == "" || id == "" {
		return OpenCodeModel{}, fmt.Errorf("model %q is not provider/model", model)
	}
	id, level := SplitLevel(id)
	return OpenCodeModel{ProviderID: provider, ID: id, Variant: level}, nil
}

// OpenCodePermission is one rule: an action (edit, bash), a resource pattern and allow, deny or ask.
type OpenCodePermission struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// RenderOpenCode returns the agent in OpenCode 2's form. o.Model is "provider/model"; one that is not is an error.
// The read-only bash allowlist is written for the launcher at each of o.MapLaunchers.
func RenderOpenCode(text string, o Options, launchers ...string) (OpenCodeAgent, error) {
	head, rest, ok := split(text)
	if !ok {
		return OpenCodeAgent{}, fmt.Errorf("agent file has no frontmatter")
	}
	scalars, nested := frontMatter(head)
	a := OpenCodeAgent{ID: scalars["name"], Description: scalars["description"], Mode: scalars["mode"], System: strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest, "---"), "\r"))}
	if a.ID == "" {
		return a, fmt.Errorf("agent file has no name")
	}
	model := scalars["model"]
	if o.Model != "" {
		model = o.Model
	}
	if model != "" {
		m, err := ParseOpenCodeModel(model)
		if err != nil {
			return a, err
		}
		a.Model = &m
	}
	for _, p := range nested["permission"] {
		a.Permissions = append(a.Permissions, OpenCodePermission{Action: p[0], Resource: "*", Effect: p[1]})
	}
	if IsReadOnly(text) {
		a.Permissions = append(a.Permissions, OpenCodePermission{"bash", "*", "deny"})
		for _, c := range openCodeBash {
			a.Permissions = append(a.Permissions, OpenCodePermission{"bash", c + " *", "allow"})
		}
		for _, l := range launchers {
			for _, py := range []string{"python", "python3"} {
				a.Permissions = append(a.Permissions, OpenCodePermission{"bash", fmt.Sprintf("%s %s run map-check lookup *", py, l), "allow"})
			}
		}
	}
	return a, nil
}

// frontMatter reads the header lines: top-level "key: value" scalars, and the "  key: value" lines under a key that
// has no value of its own (permission:), in file order. Anything deeper is not read.
func frontMatter(head []string) (map[string]string, map[string][][2]string) {
	scalars, nested := map[string]string{}, map[string][][2]string{}
	parent := ""
	for _, line := range head {
		line = strings.TrimRight(line, "\r")
		key, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if !found || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		value = unquote(strings.TrimSpace(value))
		switch {
		case strings.HasPrefix(line, "    "):
		case strings.HasPrefix(line, " "):
			if parent != "" {
				nested[parent] = append(nested[parent], [2]string{unquote(key), value})
			}
		case value == "":
			parent = key
		default:
			parent = ""
			scalars[key] = value
		}
	}
	return scalars, nested
}

// unquote reads a YAML plain, double-quoted or single-quoted scalar.
func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s[1 : len(s)-1])
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}
