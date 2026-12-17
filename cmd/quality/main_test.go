package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

// An invented project: tests under tests/ in .t files, each defined by a line starting `test "`.
const settings = `linear_team = "TST"

[quality]
test_dir = "tests"
test_suffix = ".t"
code_suffixes = [".rs"]
test_definition = '\s*test "'
suite_output = "suite.out"
static_output = "static.out"
failed_test = '^FAIL (tests/\S+)'
test_file = '^([^:]+)::'
error_line = '^! .*$'
static_failed = '^(\S+): failed'
causes_labels = "causes.toml"
known_flaky = "tests/flaky.toml"
merge_titles = ['Land (?P<slug>\S+)']
`

func runWith(args ...string) (code int, out, errs string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return code, o.String(), e.String()
}

func TestVersionEndsWithTheSuiteTag(t *testing.T) {
	code, out, _ := runWith("--version")
	if !regexp.MustCompile(`^quality v\d+\.\d+\.\d+ \(efiongs-fomo \S+\)\n$`).MatchString(out) || code != 0 {
		t.Errorf("exit %d, %q", code, out)
	}
}

func TestLandingExitsTwoOnlyForAUsageErrorOrUnusableSettings(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"factory.toml": settings, "src/a.rs": "x\n", "tests/a.t": "test \"one\"\n"}, nil)
	gitfixture.Git(t, p.Main, "checkout", "-b", "feat")
	gitfixture.Write(t, p.Main, "src/a.rs", "x\ny\n")
	gitfixture.Write(t, p.Main, "tests/a.t", "test \"one\"\ntest \"two\"\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "branch")
	gitfixture.Write(t, p.Root, "result.json", `{"outcome":"suite_red","run_id":"20261125-100000-x","failed_tests":["tests/a.t::one"],"suite_s":9}`)
	result := filepath.Join(p.Root, "result.json")

	code, out, errs := runWith("landing", "--root", p.Main, "--base", "main", "--head", "feat", "--result", result, "--outcome", "gate_red")
	if code != 0 || errs != "" || !strings.Contains(out, `"net_tests": 1`) || !strings.Contains(out, `"suite_s": 9`) || !strings.Contains(out, "\"cause\": [\n    \"time gate\",") {
		t.Errorf("a landing with --outcome: exit %d, %q, %q", code, out, errs)
	}
	code, out, _ = runWith("landing", "--root", p.Main, "--base", "nope", "--head", "feat", "--result", filepath.Join(p.Root, "gone.json"))
	if code != 0 || strings.Count(out, "null") != 8 {
		t.Errorf("nothing found is still exit 0 with every key: exit %d, %q", code, out)
	}
	for name, args := range map[string][]string{
		"no command":      {},
		"unknown command": {"bogus"},
		"unknown option":  {"--bogus"},
		"no head":         {"landing", "--root", p.Main, "--base", "main"},
		"unknown flag":    {"landing", "--root", p.Main, "--base", "main", "--head", "feat", "--bogus"},
		"stray argument":  {"landing", "--root", p.Main, "--base", "main", "--head", "feat", "x"},
		"no settings":     {"landing", "--root", p.Root, "--base", "main", "--head", "feat"},
	} {
		if code, out, _ := runWith(args...); code != 2 || strings.Contains(out, "measures") {
			t.Errorf("%s: exit %d, %q", name, code, out)
		}
	}
	if _, _, errs := runWith("landing", "--root", p.Root, "--base", "main", "--head", "feat"); !strings.Contains(errs, "factory.toml") {
		t.Errorf("a missing settings file is named: %q", errs)
	}
}
