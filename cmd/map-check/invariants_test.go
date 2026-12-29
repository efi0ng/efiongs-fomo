package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const principlesCard = `# Principles

## Quality
* **What matters most:** the owner's rulings.
* **The principles:**
  * **Fast without large quality loss.** Operate fast.
  * **Cards stay minimal.** Prune on every run.
`

const otherCard = `# Other

## Gotchas
* A retry
  repeats the write only on request.
`

const codeFile = "package thing\n\nfunc Thing() {}\n\nfunc TestThing() {}\n"

// invRepo is a git repository with a principles card, another card, a code file and the audited card.
type invRepo struct {
	t      *testing.T
	root   string
	commit string
}

func newInvRepo(t *testing.T, subject string) invRepo {
	t.Helper()
	root := t.TempDir()
	write(t, root, "docs/map/principles.md", principlesCard)
	write(t, root, "docs/map/other.md", otherCard)
	write(t, root, "docs/map/subject.md", subject)
	write(t, root, "src/thing.go", codeFile)
	write(t, root, ".github/workflows/merge.yml", "jobs:\n  merge_pure:\n    runs-on: x\n")
	git(t, root, "init", "-q")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "x")
	return invRepo{t, root, git(t, root, "rev-parse", "--short", "HEAD")}
}

func (r invRepo) card() string { return filepath.Join(r.root, "docs/map/subject.md") }

func (r invRepo) read() string {
	data, err := os.ReadFile(r.card())
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// run is `map-check invariants <command>` with the decisions written to a file.
func (r invRepo) run(command, decisions string) (int, string) {
	r.t.Helper()
	file := filepath.Join(r.t.TempDir(), "decisions.txt")
	write(r.t, filepath.Dir(file), filepath.Base(file), decisions)
	var out, errs bytes.Buffer
	code := run([]string{"invariants", command, "--root", r.root, "--card", r.card(), "--decisions", file,
		"--principles", filepath.Join(r.root, "docs/map/principles.md")}, &out, &errs)
	return code, out.String() + errs.String()
}

func card(invariants ...string) string {
	list := ""
	for _, line := range invariants {
		list += "  * " + line + "\n"
	}
	return "# Subject\n\n## Gotchas\n* The helper runs twice in one run, which the cache hides.\n\n## Quality\n* **What matters most:** speed.\n* **Invariants:**\n" +
		list + "* **Evidence a change needs:** a test.\n"
}

func block(number, words, decision, risk, because, text, move string) string {
	return fmt.Sprintf("%s. %s...\ndecision: %s\nrisk: %s\nbecause: %s\ntext: %s\nmove: %s\n\n", number, words, decision, risk, because, text, move)
}

const (
	covered   = "**Fast without large quality loss.**"
	lowRisk   = "**Cards stay minimal.** LOW: unlikely."
	oneLine   = "The queue retries a failed import only on user request."
	twentyOne = "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty twentyone"
)

func TestEachKindOfWrongReasonIsRefusedAndNamesItsRule(t *testing.T) {
	r := newInvRepo(t, card(oneLine))
	medium := func(earlier string) string {
		return "**Cards stay minimal.** MEDIUM: the earlier work " + earlier + " did this."
	}
	cases := []struct {
		name, decision, risk, because, text string
		stays                               string // "" when the reason holds, else what the problem says
	}{
		{"COVERED title", "COVERED", "-", covered, "-", ""},
		{"COVERED not a principle", "COVERED", "-", "**Always be nice.**", "-", "no principle"},
		{"BEHAVIOUR file and function", "BEHAVIOUR", "-", "`src/thing.go`, `Thing`", "-", ""},
		{"BEHAVIOUR path:name", "BEHAVIOUR", "-", "src/thing.go:TestThing", "-", ""},
		{"BEHAVIOUR no such path", "BEHAVIOUR", "-", "`src/gone.go`, `Thing`", "-", "names no path"},
		{"BEHAVIOUR function not in file", "BEHAVIOUR", "-", "`src/thing.go`, `Other`", "-", "Other is not in"},
		{"BEHAVIOUR dot path", "BEHAVIOUR", "-", "`.github/workflows/merge.yml`, `merge_pure`", "-", ""},
		{"BEHAVIOUR dot path:name, in brackets", "BEHAVIOUR", "-", "the job (.github/workflows/merge.yml:merge_pure).", "-", ""},
		{"BEHAVIOUR no such dot path", "BEHAVIOUR", "-", "`.github/workflows/gone.yml`, `merge_pure`", "-", "names no path"},
		{"BEHAVIOUR path ends the sentence", "BEHAVIOUR", "-", "`Thing` is in src/thing.go.", "-", ""},
		{"BEHAVIOUR dot path ends the sentence", "BEHAVIOUR", "-", "`merge_pure` is in .github/workflows/merge.yml.", "-", ""},
		{"BEHAVIOUR no function", "BEHAVIOUR", "-", "`src/thing.go`", "-", "names no function"},
		{"RECORDED quote", "RECORDED", "-", `other.md: "A retry repeats the write only on request."`, "-", ""},
		{"RECORDED quote not on card", "RECORDED", "-", `other.md: "A retry never repeats the write."`, "-", "is not on other.md"},
		{"RECORDED this card", "RECORDED", "-", `subject.md: "The helper runs twice in one run"`, "-", "this card"},
		{"RECORDED no quote", "RECORDED", "-", "other.md says so", "-", "quotes no sentence"},
		{"RECORDED no card", "RECORDED", "-", `gone.md: "A retry repeats the write"`, "-", "no other card"},
		{"NO-IMPACT none", "NO-IMPACT", "none", "see risk", "-", ""},
		{"NO-IMPACT low", "NO-IMPACT", lowRisk, "see risk", "-", ""},
		{"NO-IMPACT medium", "NO-IMPACT", medium("abc"), "see risk", "-", "not LOW"},
		{"NO-IMPACT unknown principle", "NO-IMPACT", "**Be quick.** LOW: x", "see risk", "-", "no principle on the principles card"},
		{"NO-IMPACT no level", "NO-IMPACT", "**Cards stay minimal.** unlikely", "see risk", "-", "no level"},
		{"KEEP commit", "KEEP", medium(r.commit), "see risk", oneLine, ""},
		{"KEEP Gotchas quote", "KEEP", medium("`The helper runs twice in one run`"), "see risk", oneLine, ""},
		{"KEEP no commit", "KEEP", medium("deadbee"), "see risk", oneLine, "names no earlier work"},
		{"KEEP only LOW", "KEEP", lowRisk, "see risk", oneLine, "MEDIUM or HIGH"},
		{"KEEP none", "KEEP", "none", "see risk", oneLine, "MEDIUM or HIGH"},
		{"KEEP too long", "KEEP", medium(r.commit), "see risk", twentyOne, "more than 20 words"},
		{"KEEP two sentences", "KEEP", medium(r.commit), "see risk", "It retries. It stops.", "more than one sentence"},
		{"KEEP issue key", "KEEP", medium(r.commit), "see risk", "The queue retries per FOMO-12 only.", "issue key"},
		{"KEEP no text", "KEEP", medium(r.commit), "see risk", "-", "no text"},
		{"unknown decision", "MAYBE", "-", "-", "-", "none of COVERED"},
	}
	for _, c := range cases {
		code, out := r.run("verify", block("1", "The queue retries a failed import", c.decision, c.risk, c.because, c.text, "-"))
		if c.stays == "" {
			if code != 0 {
				t.Errorf("%s: refused: %s", c.name, out)
			}
			continue
		}
		if code != 1 || !strings.Contains(out, "rule 1 stays ("+c.decision) || !strings.Contains(out, c.stays) {
			t.Errorf("%s: code %d, output %q, want rule 1 and %q", c.name, code, out, c.stays)
		}
	}
	code, out := r.run("verify", block("1", "A different rule entirely", "COVERED", "-", covered, "-", "-"))
	if code != 1 || !strings.Contains(out, "are not those of line 1") {
		t.Errorf("a header that is not the line's words: code %d, %q", code, out)
	}
}

func TestADecisionFileThatLeavesARuleOutOrIsUnreadableChangesNothing(t *testing.T) {
	two := card("First rule is here.", "Second rule is here.")
	good := func(n, words string) string { return block(n, words, "COVERED", "-", covered, "-", "-") }
	cases := []struct{ name, decisions, want string }{
		{"a rule left out", good("1", "First rule is here"), "rule 2: has no decision"},
		{"a rule decided twice", good("1", "First rule") + good("1", "First rule") + good("2", "Second rule"), "rule 1: has two decisions"},
		{"a rule the card lacks", good("1", "First") + good("2", "Second") + good("3", "Third"), "rule 3: the card has 2"},
		{"whole and by letters", good("1", "First") + good("1a", "First") + good("2", "Second"), "decided both whole and by letters"},
		{"a skipped letter", good("1", "First") + good("2b", "Second"), "rule 2a: has no decision"},
		{"text before a block", "Here are my decisions.\n" + good("1", "First") + good("2", "Second"), "text before the first decision block"},
	}
	for _, c := range cases {
		r := newInvRepo(t, two)
		code, out := r.run("apply", c.decisions)
		if code != 1 || !strings.Contains(out, c.want) || r.read() != two {
			t.Errorf("%s: code %d, output %q, card changed: %v", c.name, code, out, r.read() != two)
		}
	}
	r := newInvRepo(t, two)
	var out, errs bytes.Buffer
	code := run([]string{"invariants", "apply", "--root", r.root, "--card", r.card(), "--decisions", filepath.Join(r.root, "nope.txt"),
		"--principles", filepath.Join(r.root, "docs/map/principles.md")}, &out, &errs)
	if code != 2 || r.read() != two {
		t.Errorf("an unreadable file: code %d, %q, card changed: %v", code, errs.String(), r.read() != two)
	}
}

func TestALineWithAFailedDecisionStaysWordForWordWhileTheOthersAreApplied(t *testing.T) {
	lines := []string{"Covered rule one.", "Behaviour rule two.", "Recorded rule three.", "No impact rule four.", "Keep rule five.", "Plain rule six."}
	r := newInvRepo(t, card(lines...))
	decisions := block("1", "Covered rule one", "COVERED", "-", "**Not a principle.**", "-", "-") + // wrong
		block("2", "Behaviour rule two", "BEHAVIOUR", "-", "`src/thing.go`, `Missing`", "-", "-") + // wrong
		block("3", "Recorded rule three", "RECORDED", "-", `other.md: "A retry never repeats."`, "-", "-") + // wrong
		block("4", "No impact rule four", "NO-IMPACT", "**Cards stay minimal.** HIGH: x", "see risk", "-", "-") + // wrong
		block("5", "Keep rule five", "KEEP", "none", "see risk", "Five stays.", "-") + // wrong
		block("6", "Plain rule six", "COVERED", "-", covered, "-", "-") // good
	code, out := r.run("apply", decisions)
	want := card(lines[:5]...)
	if code != 1 || r.read() != want {
		t.Fatalf("code %d, card:\n%s\noutput:\n%s", code, r.read(), out)
	}
	for _, rule := range []string{"rule 1 stays (COVERED)", "rule 2 stays (BEHAVIOUR)", "rule 3 stays (RECORDED)", "rule 4 stays (NO-IMPACT)", "rule 5 stays (KEEP)", "line 6 removed"} {
		if !strings.Contains(out, rule) {
			t.Errorf("output lacks %q:\n%s", rule, out)
		}
	}
}

func TestApplyDropsRewritesEmptiesAndMoves(t *testing.T) {
	r := newInvRepo(t, card("Goes by a principle.", "Keeps one rule and\n    drops another in a wrapped line.", "Stays whole by a risk."))
	keep := "**Cards stay minimal.** MEDIUM: earlier work " + r.commit + " did this."
	decisions := block("1", "Goes by a principle", "COVERED", "-", covered, "-", "-") +
		block("2a", "Keeps one rule and drops", "KEEP", keep, "see risk", "Keeps one rule.", "The cache hides a second run.") +
		block("2b", "Keeps one rule and drops", "BEHAVIOUR", "-", "`src/thing.go`, `Thing`", "-", "-") +
		block("3", "Stays whole by a risk", "KEEP", keep, "see risk", "Stays whole.", "-")
	code, out := r.run("apply", decisions)
	want := "# Subject\n\n## Gotchas\n* The helper runs twice in one run, which the cache hides.\n* The cache hides a second run.\n\n## Quality\n* **What matters most:** speed.\n* **Invariants:**\n  * Keeps one rule.\n  * Stays whole.\n* **Evidence a change needs:** a test.\n"
	if code != 0 || r.read() != want {
		t.Fatalf("code %d, card:\n%s\noutput:\n%s", code, r.read(), out)
	}
	if !strings.Contains(out, "line 1 removed\n  was: Goes by a principle.\n  rule 1 COVERED: "+covered) || !strings.Contains(out, "line 2 rewritten, now: Keeps one rule.") {
		t.Errorf("each changed line needs its report:\n%s", out)
	}

	// every line goes: the list is omitted, a Gotchas placeholder is replaced, and an emptied Quality says None known
	r = newInvRepo(t, "# Subject\n\n## Gotchas\nNone known.\n\n## Quality\n* **Invariants:**\n  * Goes by a principle.\n  * Goes by the code.\n\n## Removed\nNone known.\n")
	decisions = block("1", "Goes by a principle", "COVERED", "-", covered, "-", "The cache hides a second run.") +
		block("2", "Goes by the code", "BEHAVIOUR", "-", "`src/thing.go`, `Thing`", "-", "-")
	code, out = r.run("apply", decisions)
	want = "# Subject\n\n## Gotchas\n* The cache hides a second run.\n\n## Quality\nNone known\n\n## Removed\nNone known.\n"
	if code != 0 || r.read() != want {
		t.Fatalf("emptied: code %d, card:\n%s\noutput:\n%s", code, r.read(), out)
	}

	// the list goes and the rest of Quality stays tight
	r = newInvRepo(t, card("Goes by a principle."))
	code, out = r.run("apply", block("1", "Goes by a principle", "COVERED", "-", covered, "-", "-"))
	want = "# Subject\n\n## Gotchas\n* The helper runs twice in one run, which the cache hides.\n\n## Quality\n* **What matters most:** speed.\n* **Evidence a change needs:** a test.\n"
	if code != 0 || r.read() != want {
		t.Fatalf("omitted: code %d, card:\n%s\noutput:\n%s", code, r.read(), out)
	}
}

func TestVerifyReportsTheSameProblemsAsApplyAndChangesNothing(t *testing.T) {
	text := card("Goes by a principle.", "Goes by nothing.")
	r := newInvRepo(t, text)
	decisions := block("1", "Goes by a principle", "COVERED", "-", covered, "-", "-") + block("2", "Goes by nothing", "COVERED", "-", "**Nope.**", "-", "-")
	code, out := r.run("verify", decisions)
	if code != 1 || !strings.Contains(out, "rule 2 stays (COVERED)") || strings.Contains(out, "removed") || r.read() != text {
		t.Fatalf("code %d, output %q, changed %v", code, out, r.read() != text)
	}
}

func TestACardIsPendingOnlyWhenItsListChangedAfterItsNewestJudgedCommit(t *testing.T) {
	r := newInvRepo(t, card("One rule here.", "Another rule here."))
	pendingNow := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run([]string{"invariants", "pending", "--root", r.root, "docs/map/subject.md"}, &out, &errs); code != 0 {
			t.Fatalf("code %d: %s", code, errs.String())
		}
		return strings.TrimSpace(out.String())
	}
	if got := pendingNow(); got != "pending" {
		t.Errorf("never judged: %q", got)
	}
	commitOn(t, r.root, "01", "Judge subject\n\nCard-invariants-judged: docs/map/subject.md")
	if got := pendingNow(); got != "not pending" {
		t.Errorf("judged and unchanged: %q", got)
	}
	write(t, r.root, "docs/map/subject.md", strings.Replace(r.read(), "Another rule here.", "Another rule changed.", 1))
	if got := pendingNow(); got != "pending" {
		t.Errorf("changed on disk since: %q", got)
	}
	commitOn(t, r.root, "02", "Edit the list")
	if got := pendingNow(); got != "pending" {
		t.Errorf("changed in a later commit: %q", got)
	}
	commitOn(t, r.root, "03", "Judge again\n\nCard-invariants-judged: docs/map/subject.md")
	write(t, r.root, "docs/map/subject.md", strings.Replace(r.read(), "Another rule changed.", "Another rule here.", 1)+"\nIntro prose moves.\n")
	if got := pendingNow(); got != "pending" {
		t.Errorf("changed back differently from the judged list: %q", got)
	}
	write(t, r.root, "docs/map/subject.md", "# Subject\n\n## Quality\nNone known\n")
	if got := pendingNow(); got != "not pending" {
		t.Errorf("a card with no list: %q", got)
	}
}

func TestInvariantsUsageErrorsAreExitTwo(t *testing.T) {
	for _, args := range [][]string{{"invariants"}, {"invariants", "verify"}, {"invariants", "bogus"}, {"invariants", "pending"}, {"invariants", "apply", "--card", "x"}} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != 2 {
			t.Errorf("%v: code %d", args, code)
		}
	}
}
