package mapcaretaker

import (
	"fmt"
	"strings"
)

// prFacts is everything the commit message and the pull request's text say.
type prFacts struct {
	card     string // the card's path
	pass     FirstPass
	report   Report
	old      string // the card at the audited head
	first    string // the card as the first pass left it, before the invariant edit
	diff     string // `git diff -U0` of the card from the head to the first pass's edit
	newCards []string
	judged   bool // the invariant list was judged and is marked so
	inv      Invariants
	invWhy   string // why the list was not judged, "" when it was or needed none
	left     []LeftOut
	checks   []string // the project's checks, all passed
}

func shortName(card string) string {
	return strings.TrimSuffix(card[strings.LastIndex(card, "/")+1:], ".md")
}

func (f prFacts) title() string { return "Map caretaker: " + shortName(f.card) }

// message is the commit's message: a subject, a line for the card and for what was done to its invariants, and the
// trailers for what was finished.
func (f prFacts) message() string {
	name := shortName(f.card)
	state := "reviewed in full"
	if !f.pass.Reviewed() {
		state = "not finished - " + f.pass.Unfinished
	}
	body := []string{name + ": " + state}
	switch {
	case f.judged:
		body = append(body, name+": invariants judged")
	case f.invWhy != "":
		body = append(body, name+": invariants not judged - "+f.invWhy)
	}
	for _, p := range f.newCards {
		body = append(body, fmt.Sprintf("%s: new card, split from %s", p, name))
	}
	lines := []string{f.title(), "", strings.Join(body, "\n"), ""}
	if f.pass.Reviewed() {
		lines = append(lines, "Card-reviewed: "+f.card)
	}
	if f.judged {
		lines = append(lines, "Card-invariants-judged: "+f.card)
	}
	return strings.Join(lines, "\n") + "\n"
}

// body is the pull request's description, sections in the order a reader checks them.
func (f prFacts) body() string {
	sections := []string{
		"The map caretaker checked the card below against the code (started by the landing daemon, run on a pod). A card reviewed in full has a " +
			"`Card-reviewed:` line in the commit, a judged invariant list a `Card-invariants-judged:` line.",
		f.protectedSection(), "## Cards\n\n" + f.cardLine(), f.removedSection(), f.correctedSection(), "Acceptance check: ok",
	}
	if len(f.newCards) > 0 {
		sections = append(sections, "## New cards\n\n"+f.newCardLines())
	}
	sections = append(sections, f.invariantsSection(), "## Static checks on the pod\n\n"+f.checkLines())
	return strings.Join(sections, "\n\n") + "\n"
}

func changedLines(diff string) (added, removed int) {
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

func (f prFacts) cardLine() string {
	if !f.pass.Reviewed() {
		return fmt.Sprintf("- `%s`: not finished - %s (the edits it made are not in this PR)", f.card, f.pass.Unfinished)
	}
	added, removed := changedLines(f.diff)
	if added+removed == 0 {
		return fmt.Sprintf("- `%s`: reviewed in full; no change", f.card)
	}
	return fmt.Sprintf("- `%s`: reviewed in full; corrected (%d lines added, %d removed)", f.card, added, removed)
}

// protectedSection lists each rule line the first pass removed or rewrote, in full, with the report line that declares it.
func (f prFacts) protectedSection() string {
	var items []string
	if f.pass.Reviewed() {
		for _, c := range changedRules(f.old, f.first) {
			now := "(removed)"
			if c.HasNow {
				now = c.Now
			}
			item := fmt.Sprintf("\n  - was: %s\n    now: %s", c.Was, now)
			if how := f.declared(c.Was); how != "" {
				item += "\n    declared: " + how
			}
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return "## Protected lines changed\n\nNone."
	}
	return fmt.Sprintf("## Protected lines changed\n\n- `%s`:%s", f.card, strings.Join(items, ""))
}

func (f prFacts) declared(was string) string {
	for _, cite := range f.report.Removed {
		if quotedIn(cite.Words, was) {
			return "removed, stated at " + cite.Where
		}
	}
	for _, cite := range f.report.Corrected {
		if quotedIn(cite.Words, was) {
			return "corrected, contradicted by " + cite.Where
		}
	}
	return ""
}

func (f prFacts) removedSection() string {
	var lines []string
	if f.pass.Reviewed() {
		for _, cite := range f.report.Removed {
			lines = append(lines, fmt.Sprintf("- `%s`: %q - %s", f.card, cite.Words, cite.Where))
		}
		if f.report.Simplified > 0 {
			lines = append(lines, fmt.Sprintf("- `%s`: %d lines simplified", f.card, f.report.Simplified))
		}
	}
	return "## Removed\n\n" + orNone(lines, "None reported.")
}

func (f prFacts) correctedSection() string {
	var lines []string
	if f.pass.Reviewed() {
		for _, cite := range f.report.Corrected {
			lines = append(lines, fmt.Sprintf("- `%s`: %q - %s", f.card, cite.Words, cite.Where))
		}
	}
	return "## Corrected\n\n" + orNone(lines, "None reported.")
}

func (f prFacts) newCardLines() string {
	var lines []string
	for _, p := range f.newCards {
		lines = append(lines, fmt.Sprintf("- `%s`: split from `%s`; its words are not reviewed, so the queue offers it", p, f.card))
	}
	return strings.Join(lines, "\n")
}

// invariantsSection says what the invariant pass did: each line removed or rewritten with its decision and reason, each
// rule whose decision failed its check (its line stays), and why the list was not judged.
func (f prFacts) invariantsSection() string {
	state := "judged: every line decided"
	switch {
	case f.invWhy != "":
		state = "not judged: " + f.invWhy
	case !f.judged:
		state = "not judged this run: its list needed no judging"
	}
	lines := []string{state}
	for _, entry := range f.inv.Entries {
		lines = append(lines, "- "+entry)
	}
	return "## Invariants\n\n" + strings.Join(lines, "\n")
}

func (f prFacts) checkLines() string {
	var lines []string
	for _, name := range f.checks {
		lines = append(lines, "- "+name+": ok")
	}
	return orNone(lines, "None configured.")
}

func orNone(lines []string, none string) string {
	if len(lines) == 0 {
		return none
	}
	return strings.Join(lines, "\n")
}
