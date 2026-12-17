package quality

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

const flakyList = "[[flaky]]\ntest = \"tests/c.t::flaky\"\nreason = \"r\"\napproved_by = \"owner\"\ndate = \"2026-11-25\"\nfollow_up = \"TST-1\"\n"

// landingRepo is a project whose main has one test file and one code file, and whose branch feat adds a test (with a
// line of body) to the first and two lines to the second.
func landingRepo(t *testing.T) (root string, files string) {
	t.Helper()
	p := gitfixture.New(t, map[string]string{"src/a.rs": "x\n", "tests/a.t": "test \"one\"\n", "tests/flaky.toml": flakyList}, nil)
	gitfixture.Git(t, p.Main, "checkout", "-b", "feat")
	gitfixture.Write(t, p.Main, "src/a.rs", "x\ny\nz\n")
	gitfixture.Write(t, p.Main, "tests/a.t", "test \"one\"\ntest \"two\"\n  body\n")
	gitfixture.Git(t, p.Main, "commit", "-am", "branch")
	return p.Main, t.TempDir()
}

func causeOf(report *linear.Object) any { return report.Get("cause") }

func TestLandingFiguresAndCauseOnARealRepository(t *testing.T) {
	s := load(t, settingsText)
	root, files := landingRepo(t)
	write := func(name, text string) string {
		gitfixture.Write(t, files, name, text)
		return filepath.Join(files, name)
	}
	log := write("t.jsonl", `{"type":"test","id":"a","setup":1,"call":2,"teardown":1,"outcome":"passed"}`+"\n")
	green := write("green.json", `{"outcome":"landed","run_id":"20261125-100000-x","setup_s":70,"suite_s":200.5}`)
	args := LandingArgs{Root: root, Base: "main", Head: "feat", ResultFile: green, LogFile: log}

	want := `{
  "measures": {
    "net_tests": 1,
    "test_lines": 2,
    "code_lines": 2,
    "tests_per_code_line": 1.0,
    "bring_up_s": 70,
    "suite_s": 200.5,
    "fixture_share": 0.5
  },
  "cause": null
}`
	if got := linear.Encode(s.Landing(args)); got != want {
		t.Errorf("a green landing:\n%s", got)
	}

	red := write("red.json", `{"outcome":"suite_red","run_id":"20261125-100000-x","failed_tests":["tests/c.t::flaky"]}`)
	causes := []struct {
		name string
		args LandingArgs
		want any
	}{
		{"every failure on the merged tree's list", LandingArgs{ResultFile: red, FlakyRef: "main"}, []any{CauseLoad, "every failure is on the known-flaky list"}},
		{"the list defaults to the head's", LandingArgs{ResultFile: red}, []any{CauseLoad, "every failure is on the known-flaky list"}},
		{"a changed file is the branch's", LandingArgs{ResultFile: write("b.json", `{"outcome":"suite_red","run_id":"20261125-100000-x","failed_tests":["tests/a.t::one"]}`)}, []any{CauseBranch, "a failing test is in a file the branch changed"}},
		{"--outcome decides the time gate over the result's", LandingArgs{ResultFile: red, Outcome: "gate_red"}, []any{CauseGate, "the time gate failed"}},
		{"--outcome decides the static check over the result's", LandingArgs{ResultFile: green, Outcome: "static_red", OutFile: write("static.out", "lint: failed: exit 1\n")}, []any{CauseStatic, "lint"}},
		{"a green outcome has no cause", LandingArgs{ResultFile: green}, nil},
		{"a flaky list that cannot be read", LandingArgs{ResultFile: red, FlakyRef: "nope"}, nil},
		{"the run's output that cannot be read", LandingArgs{ResultFile: red, OutFile: filepath.Join(files, "gone.out")}, nil},
		{"a diff that cannot be read", LandingArgs{ResultFile: red, Base: "nope"}, nil},
		{"a result that cannot be read", LandingArgs{ResultFile: write("bad.json", "{oops"), Outcome: "gate_red"}, nil},
	}
	for _, c := range causes {
		a := c.args
		a.Root, a.Head = root, "feat"
		if a.Base == "" {
			a.Base = "main"
		}
		got := causeOf(s.Landing(a))
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: cause %v, want %v", c.name, got, c.want)
		}
	}

	// No base or no head: the cause is still found, with the branch rule skipped (the file a failing test is in is
	// unknown, so the failure that the branch changed reads as any other).
	changed := write("c.json", `{"outcome":"suite_red","run_id":"20261125-100000-x","failed_tests":["tests/a.t::one"]}`)
	for name, a := range map[string]LandingArgs{
		"no base": {Root: root, Head: "feat", ResultFile: changed},
		"no head": {Root: root, Base: "main", FlakyRef: "main", ResultFile: changed},
	} {
		if got, want := causeOf(s.Landing(a)), fmt.Sprint([]any{CauseUnclassified, "no rule matched"}); fmt.Sprint(got) != want {
			t.Errorf("%s: cause %v, want %v", name, got, want)
		}
	}

	// A landing is never held up by its own measuring: every key is there, null where it could not be found, and a
	// failing pod part leaves the branch figures.
	slow := write("slow.json", `{"outcome":"landed","run_id":"20261125-100000-x","setup_s":"slow","suite_s":9}`)
	for name, a := range map[string]LandingArgs{
		"no commit":  {Root: root, Base: "nope", Head: "feat", ResultFile: green},
		"no root":    {Root: filepath.Join(files, "gone"), Base: "main", Head: "feat"},
		"slow time":  {Root: root, Base: "main", Head: "feat", ResultFile: slow},
		"no log":     {Root: root, Base: "main", Head: "feat", ResultFile: green, LogFile: filepath.Join(files, "gone.jsonl")},
		"empty base": {Root: root, Head: "feat"},
	} {
		m, _ := s.Landing(a).Get("measures").(*linear.Object)
		if m.Len() != len(MeasureKeys) {
			t.Errorf("%s: %d keys, want every one", name, m.Len())
		}
		branch, pod := m.Get("net_tests") != nil, m.Get("suite_s") != nil
		wantBranch := name != "no commit" && name != "no root" && name != "empty base"
		wantPod := name == "no commit" || name == "no log"
		if branch != wantBranch || pod != wantPod {
			t.Errorf("%s: branch figures %v pod figures %v, want %v %v", name, branch, pod, wantBranch, wantPod)
		}
	}
	if m, _ := s.Landing(LandingArgs{Root: root, Base: "main", Head: "feat", ResultFile: green, LogFile: filepath.Join(files, "gone.jsonl")}).Get("measures").(*linear.Object); m.Get("fixture_share") != nil || m.Get("bring_up_s") == nil {
		t.Error("a log that is gone leaves only the set-up share out")
	}
}
