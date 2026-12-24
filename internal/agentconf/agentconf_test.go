package agentconf

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := map[string]struct {
		text string
		want Config
	}{
		"empty file":   {"", Config{Harness: map[string]Harness{}}},
		"other tables": {"# c\nlinear_team = \"X\"\n[report]\nurl = \"u\"\n", Config{Harness: map[string]Harness{}}},
		"partial":      {"[agents]\n[agents.opencode]\nmodel = \"openai/m\"\n", Config{Harness: map[string]Harness{"opencode": {Model: "openai/m"}}}},
		"full": {`[agents]
package = "v1.2.3"
[agents.claude]
model = "opus"
[agents.claude.models]
efiongs-fomo-step-executor = "sonnet"
`, Config{Package: "v1.2.3", Harness: map[string]Harness{"claude": {Model: "opus", Models: map[string]string{"efiongs-fomo-step-executor": "sonnet"}}}}},
		"harness list": {"[agents]\nharnesses = [\"claude\"]\n[agents.claude]\nmodel = \"opus\"\n[agents.opencode]\nmodel = \"openai/m\"\n",
			Config{Harnesses: []string{"claude"}, Harness: map[string]Harness{"claude": {Model: "opus"}}}},
	}
	for name, c := range cases {
		got, err := Parse(c.text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, h := range Harnesses { // an unconfigured harness is the zero value: the package's defaults
			if !reflect.DeepEqual(got.Harness[h], c.want.Harness[h]) {
				t.Errorf("%s: %s = %+v, want %+v", name, h, got.Harness[h], c.want.Harness[h])
			}
		}
		if !reflect.DeepEqual(got.Harnesses, c.want.Harnesses) {
			t.Errorf("%s: harnesses %v", name, got.Harnesses)
		}
		if got.Package != c.want.Package {
			t.Errorf("%s: package %q", name, got.Package)
		}
	}
}

func TestParseRefusesWhatItDoesNotKnow(t *testing.T) {
	for text, named := range map[string]string{
		"[agents]\nmodel = \"x\"\n":           "agents.model",
		"[agents.claude]\nmodle = \"x\"\n":    "agents.claude.modle",
		"[agents.codex]\nmodel = \"x\"\n":     "agents.codex",
		"[agents]\npackage = \"main\"\n":      "main",
		"[agents]\npackage = \"v1.2\"\n":      "v1.2",
		"[agents]\npackage = \"^1.x\"\n":      "^1.x",
		"[agents]\noptional = [\"../x\"]\n":   "../x",
		"[agents]\nharnesses = [\"codex\"]\n": "codex",
	} {
		if _, err := Parse(text); err == nil || !strings.Contains(err.Error(), named) {
			t.Errorf("%q: error %v does not name %q", text, err, named)
		}
	}
}

func TestRequirement(t *testing.T) {
	cases := []struct {
		text    string
		matches []string
		not     []string
	}{
		{"", []string{"v0.0.1", "v9.9.9"}, nil},
		{"1.2.3", []string{"v1.2.3"}, []string{"v1.2.4", "v1.2.2"}},
		{"v1.2.3", []string{"v1.2.3"}, []string{"v1.2.4"}},
		{"^1.2.3", []string{"v1.2.3", "v1.9.0"}, []string{"v1.2.2", "v2.0.0"}},
		{"^0.1.3", []string{"v0.1.3", "v0.1.9"}, []string{"v0.1.2", "v0.2.0"}},
		{"^0.0.3", []string{"v0.0.3"}, []string{"v0.0.4", "v0.1.0"}},
		{"~1.2.3", []string{"v1.2.3", "v1.2.9"}, []string{"v1.3.0", "v1.2.2"}},
		{">=1.2.3", []string{"v1.2.3", "v1.10.0", "v2.0.0"}, []string{"v1.2.2", "v0.9.9"}},
	}
	for _, c := range cases {
		r, err := ParseRequirement(c.text)
		if err != nil {
			t.Fatalf("%q: %v", c.text, err)
		}
		for _, tag := range c.matches {
			if !r.Matches(tag) {
				t.Errorf("%q should meet %s", c.text, tag)
			}
		}
		for _, tag := range c.not {
			if r.Matches(tag) {
				t.Errorf("%q should not meet %s", c.text, tag)
			}
		}
	}
	for _, bad := range []string{"main", "latest", "1.2", "1.x", "^1.2", "*", "<1.2.3", "^^1.2.3", "01.2.3"} {
		if _, err := ParseRequirement(bad); err == nil {
			t.Errorf("%q was read as a requirement; a branch or a partial version must be refused", bad)
		}
	}
	if tag, ok := (Config{Package: "^1.2.3"}).Require().Exact(); ok {
		t.Errorf("a range is not an exact version: %s", tag)
	}
}

// A leftover PI setting is one warning naming what to remove; the rest of the file still counts.
func TestParseWarnsOfLeftoverPISettings(t *testing.T) {
	cases := map[string]struct{ text, warning string }{
		"table":     {"[agents.pi]\nmodel = \"openai/m\"\n[agents.pi.models]\nx = \"y\"\n", "[agents.pi]"},
		"harnesses": {"[agents]\nharnesses = [\"claude\", \"pi\"]\n", "agents.harnesses"},
	}
	for name, c := range cases {
		cfg, err := Parse(c.text + "[agents.claude]\nmodel = \"opus\"\n")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(cfg.Warnings) != 1 || !strings.HasPrefix(cfg.Warnings[0], "warning: ") || !strings.Contains(cfg.Warnings[0], c.warning) {
			t.Errorf("%s: warnings %q, want one naming %s", name, cfg.Warnings, c.warning)
		}
		if cfg.Harness["claude"].Model != "opus" || slices.Contains(cfg.Harnesses, "pi") {
			t.Errorf("%s: %+v", name, cfg)
		}
	}
}

// The retired PI settings warn once and are never validated: a repeated "pi" entry is one warning, and the contents of
// [agents.pi] are ignored whatever they hold.
func TestParseRetiredPiSettingsWarnOnceAndAreNotValidated(t *testing.T) {
	cfg, err := Parse("[agents]\nharnesses = ['claude', 'pi', 'pi']\n")
	if err != nil || len(cfg.Warnings) != 1 {
		t.Errorf("want one warning for agents.harnesses, got %q, %v", cfg.Warnings, err)
	}
	cfg, err = Parse("[agents.claude]\nmodel = 'opus'\n[agents.pi]\nmodel = 'openai/old'\nretired_option = true\n")
	if err != nil || len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], "[agents.pi]") {
		t.Errorf("want one warning for the ignored table, got %q, %v", cfg.Warnings, err)
	}
}
