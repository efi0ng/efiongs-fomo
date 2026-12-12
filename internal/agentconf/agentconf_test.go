package agentconf

import (
	"reflect"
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
		"partial":      {"[agents]\n[agents.pi]\nmodel = \"openai/m\"\n", Config{Harness: map[string]Harness{"pi": {Model: "openai/m"}}}},
		"full": {`[agents]
package = "v1.2.3"
[agents.claude]
model = "opus"
[agents.claude.models]
efiongs-fomo-step-executor = "sonnet"
`, Config{Package: "v1.2.3", Harness: map[string]Harness{"claude": {Model: "opus", Models: map[string]string{"efiongs-fomo-step-executor": "sonnet"}}}}},
		"harness list": {"[agents]\nharnesses = [\"claude\"]\n[agents.claude]\nmodel = \"opus\"\n[agents.pi]\nmodel = \"openai/m\"\n",
			Config{Harnesses: []string{"claude"}, Unlisted: []string{"pi"}, Harness: map[string]Harness{"claude": {Model: "opus"}}}},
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
		if !reflect.DeepEqual(got.Unlisted, c.want.Unlisted) || !reflect.DeepEqual(got.Harnesses, c.want.Harnesses) {
			t.Errorf("%s: harnesses %v, unlisted %v", name, got.Harnesses, got.Unlisted)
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
		"[agents]\nharnesses = [\"codex\"]\n": "codex",
	} {
		if _, err := Parse(text); err == nil || !strings.Contains(err.Error(), named) {
			t.Errorf("%q: error %v does not name %q", text, err, named)
		}
	}
}
