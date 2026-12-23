package mapcaretaker

import (
	"strings"
	"testing"
)

const card = "docs/map/a.md"

const oldCard = `---
paths:
  - tools/x.py
---
# A

## Gotchas
* Never start two copies of ` + "`LEASE_SECONDS`" + `.
* The lease lasts 1800 seconds.
* The poller runs ` + "`tools/poller.py`" + ` hourly.
* It is ` + "`slow`" + ` [off-repo].

## Quality
* **Invariants:**
  * A pod must carry the box prefix.
  * A lease is never renewed
    after it ends.
`

var places = map[string]string{
	"tools/limits.py": "LEASE_SECONDS = 1800\n# never two copies\n",
	"docs/map/b.md":   "# B\n\n## Gotchas\n* **Lease:** one only\n",
	"tools/poller.py": "def poll(): pass\n",
}

const gone = "* The poller runs `tools/poller.py` hourly.\n"

func cite(words, where string) Cite { return Cite{words, where} }

// run checks edit new against oldCard with the given report lines.
func run(new string, removed, corrected []Cite, newCards ...string) []string {
	return Check(Edit{
		Card: card, Old: oldCard, New: new, NewCards: newCards,
		Report:    Report{Removed: removed, Corrected: corrected},
		ReadPlace: func(path string) (string, bool) { text, ok := places[path]; return text, ok },
	})
}

func mentions(t *testing.T, failures []string, want ...string) {
	t.Helper()
	joined := strings.Join(failures, "\n")
	if len(want) == 0 && len(failures) > 0 {
		t.Fatalf("want no failure, got %v", failures)
	}
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Fatalf("want %q in %v", w, failures)
		}
	}
	if len(want) > 0 && len(failures) == 0 {
		t.Fatalf("want a failure with %q, got none", want)
	}
}

func TestRuleA(t *testing.T) {
	withoutNever := strings.Replace(oldCard, "* Never start two copies of `LEASE_SECONDS`.\n", "", 1)
	reworded := strings.Replace(oldCard, "Never start two copies", "Start one copy", 1)
	marked := strings.Replace(oldCard, "of `LEASE_SECONDS`.", "of `LEASE_SECONDS` [off-repo].", 1)
	twoRules := strings.Replace(strings.Replace(oldCard, "* Never start two copies of `LEASE_SECONDS`.", "* Start one copy of `LEASE_SECONDS`.", 1),
		"* The poller runs `tools/poller.py` hourly.", "* The poller must run `tools/poller.py` daily.", 1)
	limits := "tools/limits.py (LEASE_SECONDS)"
	cases := []struct {
		name               string
		new                string
		removed, corrected []Cite
		want               []string // empty: accepted
	}{
		{"removed rule, undeclared", withoutNever, nil, nil, []string{`was removed and no report line declares it`, "declare it as corrected"}},
		{"removed rule, declared", withoutNever, []Cite{cite("Never start two copies", limits)}, nil, nil},
		{"case, backticks and pieces in order", withoutNever, []Cite{cite("never start ... of LEASE_SECONDS", "tools/limits.py")}, nil, nil},
		{"pieces out of order", withoutNever, []Cite{cite("of LEASE_SECONDS ... never start", "tools/limits.py")}, nil, []string{"no report line declares it"}},
		{"rewritten rule, undeclared", reworded, nil, nil, []string{"was rewritten"}},
		{"rewritten rule, corrected", reworded, nil, []Cite{cite("Never start two", limits)}, nil},
		{"a mark alone is no change", marked, nil, nil, nil},
		// The agreed differences from the Python check: a quote that fits other lines of the card clears nothing.
		{"quote fits two rule lines", twoRules, nil, []Cite{cite("must", limits), cite("never", limits)}, []string{"matches other lines of the card too"}},
		{"each changed rule line has its own line", twoRules, []Cite{cite("The poller must run", "tools/poller.py")}, []Cite{cite("Never start two copies", limits)}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { mentions(t, run(c.new, c.removed, c.corrected), c.want...) })
	}
	if got := Check(Edit{Card: card, Old: marked, New: oldCard, ReadPlace: func(string) (string, bool) { return "", false }}); got != nil {
		t.Fatalf("a mark removed alone is no change: %v", got)
	}
}

func TestRuleB(t *testing.T) {
	new := strings.Replace(strings.Replace(oldCard, gone, "", 1), "* The lease lasts 1800 seconds.\n", "", 1)
	tokens := func(failures []string) string {
		var found []string
		for _, f := range failures {
			found = append(found, strings.Split(f, `"`)[1])
		}
		return strings.Join(found, ",")
	}
	if got := tokens(run(new, nil, nil)); got != "1800,tools/poller.py" {
		t.Fatalf("gone tokens: %q", got)
	}
	mentions(t, run(new, nil, nil), "is gone and no report line accounts for it", `put "1800" back`)
	both := []Cite{cite("The poller runs", "tools/poller.py"), cite("The lease lasts", "tools/limits.py")}
	mentions(t, run(new, both, nil)) // the cited place's text (1800) and its own path
	fixed := []Cite{cite("The poller runs `tools/poller.py` hourly", "tools/limits.py"), cite("The lease lasts 1800", "tools/limits.py")}
	mentions(t, run(new, nil, fixed))
	if got := tokens(run(new, []Cite{cite("The poller runs", "docs/map/b.md")}, nil)); got != "1800,tools/poller.py" {
		t.Fatalf("a place that does not state them: %q", got)
	}
	mentions(t, run(new, []Cite{cite("The poller runs", "docs/map/b.md")}, nil, "`tools/poller.py` 1800 moved"))
	mentions(t, run(strings.Replace(oldCard, "`slow`", "`quick`", 1), nil, []Cite{cite("It is slow", "tools/limits.py")}))
	polls := strings.Replace(oldCard, "* It is `slow`", "* Polls every 60 seconds.\n* It is `slow`", 1)
	got := Check(Edit{Card: card, Old: polls, New: strings.Replace(polls, "60", "600", 1), ReadPlace: func(string) (string, bool) { return "", false }})
	if tokens(got) != "60" { // a number is held as a word, not a part of a longer one
		t.Fatalf("60 -> 600: %v", got)
	}
}

func TestRuleC(t *testing.T) {
	new := strings.Replace(oldCard, gone, "", 1)
	cases := []struct {
		where string
		fails bool
	}{
		{"tools/poller.py (poll)", false}, {"tools/poller.py `missing_name`", true}, {"tools/nowhere.py", true}, {"the poller", true},
		{"docs/map/b.md [Lease]", false}, {"docs/map/b.md `Gotchas`", false}, {"docs/map/b.md `a line only in its text`", true},
		{"docs/map/b.md [the card](b.md)", false},
		{"docs/map/a.md `Gotchas`", true}, // the card itself is no place
	}
	for _, c := range cases {
		failures := run(new, []Cite{cite("The poller runs", c.where)}, nil)
		if has := strings.Contains(strings.Join(failures, "\n"), "the place cited for the removed line"); has != c.fails {
			t.Errorf("%s: failures %v, want a place failure: %v", c.where, failures, c.fails)
		}
	}
	mentions(t, run(new, []Cite{cite("The poller runs", "tools/nowhere.py")}, []Cite{cite("x", "tools/limits.py")}), "names no existing file")
}

func TestInvariantListIsLeftAlone(t *testing.T) {
	list := "  * A pod must carry the box prefix.\n  * A lease is never renewed\n    after it ends.\n"
	reportAll := []Cite{cite("A pod must carry", "tools/limits.py"), cite("A lease is never renewed", "tools/limits.py")}
	cases := []struct {
		name     string
		new      string
		newCards []string
		want     string
	}{
		{"rewritten, even with a corrected line", strings.Replace(oldCard, "box prefix", "prefix", 1), nil, "was rewritten or moved"},
		{"dropped", strings.Replace(oldCard, list, "", 1), nil, "was removed"},
		{"added", oldCard + "  * A new rule.\n", nil, "was added"},
		{"reordered", strings.Replace(oldCard, list, "  * A lease is never renewed\n    after it ends.\n  * A pod must carry the box prefix.\n", 1), nil, "was rewritten or moved"},
		{"moved whole to a new card", strings.Replace(oldCard, "  * A pod must carry the box prefix.\n", "", 1), []string{"## Quality\n* **Invariants:**\n  * A pod must carry the box prefix.\n"}, ""},
		{"a new card with a line the card did not have", strings.Replace(oldCard, "hourly", "daily", 1), []string{"## Quality\n* **Invariants:**\n  * A made-up rule.\n"}, "which the card did not have"},
		{"other text edited, list untouched", strings.Replace(oldCard, "hourly", "daily", 1), nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.want == "" {
				mentions(t, run(c.new, nil, reportAll, c.newCards...))
				return
			}
			mentions(t, run(c.new, nil, reportAll, c.newCards...), c.want)
		})
	}
}

func TestReportGrammarAndVerdicts(t *testing.T) {
	g := NewGrammar("docs/map")
	text := "docs/map/x.md: removed - \"other\" - tools/y.py\n" +
		"docs/map/a.md: removed - \"x\" - tools/y.py `name`\n" +
		"`docs/map/a.md: corrected - \"z\" - tools/y.py (`other`)`\n" +
		"`docs/map/a.md: removed - \"w\" - tools/y.py`\n" +
		"docs/map/a.md: simplified - 3 lines\n"
	got := g.Parse(text, card)
	if len(got.Removed) != 2 || got.Removed[0] != cite("x", "tools/y.py `name`") || got.Removed[1] != cite("w", "tools/y.py") ||
		len(got.Corrected) != 1 || got.Corrected[0] != cite("z", "tools/y.py (`other`)") || got.Simplified != 3 {
		t.Fatalf("parsed %+v", got)
	}
	cards := []string{"docs/map/a.md", "docs/map/b.md", "docs/map/c.md"}
	final := "docs/map/a.md: reviewed in full\n```\ndocs/map/b.md: not finished - cadence unknown\ndocs/map/c.md: reviewed in full\n```\n"
	v := g.Verdicts(final, cards)
	if v[cards[0]] != "" || v[cards[1]] != "cadence unknown" || v[cards[2]] != "" {
		t.Fatalf("verdicts %v", v)
	}
	// An earlier line never counts: only the last as many lines as cards.
	v = g.Verdicts("docs/map/a.md: reviewed in full\nsome words\nmore words\n", cards[:1])
	if v[cards[0]] != NoVerdict {
		t.Fatalf("an earlier line counted: %v", v)
	}
}

// Claim: a new card of a split holds only invariants the old card had, each as often as it had it, even when the card's own text is unchanged.
func TestASplitsNewCardNeverHoldsAnInvariantTheCardLackedOrHeldOnce(t *testing.T) {
	list := "\n## Quality\n\n* **Invariants:**\n  * Polling stops before shutdown.\n"
	base := "# Polling\n" + list + "  * Startup waits for configuration.\n"
	fresh := "# Details\n" + list
	if got := Check(Edit{Old: "# Polling\n\nSee [d](d.md).\n", New: "# Polling\n\nSee [d](d.md).\n", NewCards: []string{fresh}}); len(got) == 0 {
		t.Error("an unjudged invariant in a new card was accepted beside an unchanged card")
	}
	moved := strings.Replace(base, "  * Polling stops before shutdown.\n", "", 1)
	if got := Check(Edit{Old: base, New: moved, NewCards: []string{fresh}}); len(got) != 0 {
		t.Errorf("a whole-line move was refused: %v", got)
	}
	if got := Check(Edit{Old: base, New: moved, NewCards: []string{fresh, fresh}}); len(got) == 0 {
		t.Error("two copies of one invariant were accepted as a move")
	}
}

func TestARuleNestedUnderABoldAvoidItemNeedsAReport(t *testing.T) {
	before := "# Card\n\n## Notes\n\n* **Avoid:**\n  * Do uploads after consent.\n  * Queue exports after sign-off.\n* Other item.\n"
	if got := Check(Edit{Card: card, Old: before, New: strings.Replace(before, "  * Queue exports after sign-off.\n", "", 1)}); len(got) == 0 {
		t.Fatal("a rule under a bold Avoid item was removed without a report")
	}
	if got := Check(Edit{Card: card, Old: before, New: strings.Replace(before, "* Other item.", "* Another item.", 1)}); len(got) != 0 {
		t.Fatalf("an item after the Avoid list is not a rule: %v", got)
	}
}
