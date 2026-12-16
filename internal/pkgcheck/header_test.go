package pkgcheck

import (
	"strings"
	"testing"
)

func headerOf(description string) string {
	return "---\nname: x\ndescription: " + description + "\nmodel: m\n---\nbody\n"
}

func withExtra(extra string) string { return "---\nname: x\ndescription: y\n" + extra + "\n---\n" }

// The rule table of the package's test_headers.py, one line each, with the same verdicts.
func TestTheHeaderRuleKeepsTheYAMLSubsetTheHeadersUse(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		ok   bool
	}{
		"the header that hid the step executor":    {headerOf("reports back with evidence, including `Tests: +A -R = net N (budget B)` and more."), false},
		"the same, quoted":                         {headerOf("\"reports back with evidence, including `Tests: +A -R = net N (budget B)`.\""), true},
		"a plain value with a colon at the end":    {headerOf("its net tests against its budget (`net:` line)"), true},
		"a single-quoted value with ': '":          {headerOf("'it''s fine: quoted'"), true},
		"unclosed single quote":                    {headerOf("'unclosed"), false},
		"a stray inner double quote":               {headerOf(`"bad " inner"`), false},
		"an escaped inner double quote":            {headerOf(`"escaped \" inner"`), true},
		"a comment in a plain value":               {headerOf("text # a comment"), false},
		"a value starting with a backtick":         {headerOf("`starts with a backtick`"), false},
		"a folded block scalar":                    {"---\nname: x\ndescription: >\n  folded: text\n\n  more # here\n---\n", true},
		"no description":                           {"---\nname: x\n---\n", false},
		"a plain value continued on the next line": {"---\nname: x\ndescription: y\n  continued plain line\n---\n", false},
		"nested maps":                              {withExtra("permission:\n  edit: deny\n  bash:\n    \"*\": deny\n    \"git log*\": allow\n    'git *': ask"), true},
		"a map and a key after it":                 {withExtra("permission:\n  edit: deny\nmodel: m"), true},
		"a nested value with ': '":                 {withExtra("permission:\n  bash:\n    a: b: c"), false},
		"a nested comment as a value":              {withExtra("permission:\n  edit: #deny"), false},
		"an unquoted nested key with a star":       {withExtra("permission:\n  bash:\n    git log*: allow"), false},
		"an indent that matches no open map":       {withExtra("permission:\n   edit: deny\n  bash: deny"), false},
		"a key with no value and no nested lines":  {withExtra("permission:\nmodel: m"), false},
		"a nested line that is no key":             {withExtra("permission:\n  just text"), false},
		"a nested line under a key with a value":   {withExtra("permission: x\n  edit: deny"), false},
	} {
		head, ok := splitHead(c.text)
		if !ok {
			t.Fatalf("%s: no front matter in the fixture", name)
		}
		if got := headerProblems(head, "name", "description"); (len(got) == 0) != c.ok {
			t.Errorf("%s: problems %q", name, got)
		}
	}
	if _, ok := splitHead("name: x\n"); ok {
		t.Error("a file with no '---' lines has front matter")
	}
	if got := strings.Join(headerProblems([]string{"name: x"}, "name", "description"), "|"); got != `missing "description"` {
		t.Errorf("got %q", got)
	}
}
