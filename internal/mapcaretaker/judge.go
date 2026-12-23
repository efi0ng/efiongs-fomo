package mapcaretaker

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cardtext"
)

// Edit is one card's edit and what the pass said about it. The judge reads nothing else.
type Edit struct {
	Card     string // the card's path, as the report lines name it
	Old, New string // its text at the audited head and as the pass left it
	Report   Report
	// NewCards are the texts of the cards a split added.
	NewCards []string
	// ReadPlace is the text of a file of the clone, false for a path that is not a file there.
	ReadPlace func(path string) (string, bool)
}

const fix = "declare it as corrected with the code place that contradicts it, report it as removed with where it is stated, or put the words back"

// Check is the acceptance check of one card's edit, a mechanical test with no model. It returns one line for each
// failure; none means the edit is accepted. For the card's old text, its new text and its report lines:
//
//	I. the invariant list is left as it was (compared through cardtext). A split may move a line whole into a new card;
//	   a `corrected` line never excuses a change.
//	A. a rule line the edit removed or rewrote needs its own `removed` or `corrected` line, quoting enough of it to match
//	   no other line of the card, so one report line never clears two. A line whose only change is an added or removed
//	   [off-repo] mark is no change.
//	B. a backticked span or a number of two or more digits of the old body that is gone from the new body (and from the new
//	   cards of a split) is accounted for by a `corrected` line's quoted words, or by the text (or the path) of a place a
//	   `removed` line cites.
//	C. every place a `removed` or `corrected` line cites names a file that exists and, when it also names something in
//	   backticks or brackets, a name in it. The card's own invariant list is not such a place.
func Check(e Edit) []string {
	if e.Old == e.New && len(e.NewCards) == 0 {
		return nil
	}
	moved, failures := invariantFailures(e)
	failures = append(failures, ruleFailures(e, moved)...)
	var removedPlaces []citedPlace
	for _, group := range []struct {
		kind  string
		lines []Cite
	}{{"removed", e.Report.Removed}, {"corrected", e.Report.Corrected}} {
		found, places := citedFailures(e, group.kind, group.lines)
		failures = append(failures, found...)
		if group.kind == "removed" {
			removedPlaces = places
		}
	}
	return append(failures, vanishedFailures(e, removedPlaces)...)
}

// invariantFailures holds the invariant list to what it was. A line of the old list that a new card of a split holds whole
// has moved; the card's list without the moved lines must equal the new list, and a new card may hold only lines the old
// list had. It returns the text of the card's old lines that moved, for rule A.
func invariantFailures(e Edit) (moved map[string]bool, failures []string) {
	_, oldItems := cardtext.InvariantList(e.Old)
	oldLines := strings.Split(e.Old, "\n")
	had, held := map[string]int{}, map[string]int{}
	for _, item := range oldItems {
		had[item.Text]++
	}
	for _, text := range e.NewCards {
		for _, line := range cardtext.Invariants(text) {
			// a line may be moved as often as the old list had it: a copy is a new invariant
			held[line]++
			if held[line] > had[line] {
				failures = append(failures, fmt.Sprintf("%s: a new card holds the invariant %q, which the card did not have: an invariant is changed only by the invariant pass", e.Card, clip(line, 70)))
			}
		}
	}
	moved, kept := map[string]bool{}, []string{}
	for _, item := range oldItems {
		if held[item.Text] == 0 {
			kept = append(kept, item.Text)
			continue
		}
		held[item.Text]--
		for _, line := range oldLines[item.First : item.Last+1] {
			moved[line] = true
		}
	}
	now := cardtext.Invariants(e.New)
	for i := 0; i < max(len(kept), len(now)); i++ {
		switch {
		case i >= len(now):
			return moved, append(failures, fmt.Sprintf("%s: the invariant %q was removed: an invariant is changed only by the invariant pass, never by a report line", e.Card, clip(kept[i], 70)))
		case i >= len(kept):
			return moved, append(failures, fmt.Sprintf("%s: the invariant %q was added: an invariant is changed only by the invariant pass", e.Card, clip(now[i], 70)))
		case kept[i] != now[i]:
			return moved, append(failures, fmt.Sprintf("%s: the invariant %q was rewritten or moved: an invariant is changed only by the invariant pass, never by a report line", e.Card, clip(kept[i], 70)))
		}
	}
	return moved, failures
}

// ruleFailures is rule A. Each changed rule line is cleared by one report line whose quote matches it and no other line
// of the card; a quote that matches others as well clears nothing.
func ruleFailures(e Edit, moved map[string]bool) []string {
	var failures []string
	oldLines := strings.Split(e.Old, "\n")
	for _, c := range changedRules(e.Old, e.New) {
		if moved[c.Was] {
			continue
		}
		cleared, ambiguous := false, ""
		for _, cite := range append(append([]Cite{}, e.Report.Removed...), e.Report.Corrected...) {
			if !quotedIn(cite.Words, c.Was) {
				continue
			}
			if matching(oldLines, cite.Words) == 1 {
				cleared = true
				break
			}
			ambiguous = cite.Words
		}
		what := "removed"
		if c.HasNow {
			what = "rewritten"
		}
		switch {
		case cleared:
		case ambiguous != "":
			failures = append(failures, fmt.Sprintf("%s: the protected line %q was %s and the quote %q matches other lines of the card too: give each changed line its own report line, quoting enough of it to match no other line", e.Card, clip(strings.TrimSpace(c.Was), 90), what, clip(ambiguous, 60)))
		default:
			failures = append(failures, fmt.Sprintf("%s: the protected line %q was %s and no report line declares it: %s", e.Card, clip(strings.TrimSpace(c.Was), 90), what, fix))
		}
	}
	return failures
}

// matching is how many of lines the quoted words occur in.
func matching(lines []string, words string) int {
	n := 0
	for _, line := range lines {
		if quotedIn(words, line) {
			n++
		}
	}
	return n
}

// citedPlace is a place a report line cites that exists: its path and text.
type citedPlace struct{ path, text string }

// citedFailures is rule C for the lines of one kind, with the places that exist.
func citedFailures(e Edit, kind string, cites []Cite) ([]string, []citedPlace) {
	var failures []string
	var places []citedPlace
	for _, cite := range cites {
		path, ok := placeOf(cite.Where)
		text := ""
		if ok {
			text, ok = e.ReadPlace(path)
		}
		if !ok {
			failures = append(failures, fmt.Sprintf("%s: the place cited for the %s line %q (%s) names no existing file: cite the file where it is stated", e.Card, kind, clip(cite.Words, 60), cite.Where))
			continue
		}
		if path == e.Card {
			failures = append(failures, fmt.Sprintf("%s: the place cited for the %s line %q is the card itself: cite the file where it is stated", e.Card, kind, clip(cite.Words, 60)))
			continue
		}
		places = append(places, citedPlace{path, text})
		for _, name := range namesIn(cite.Where, path) {
			if !hasName(text, name, strings.HasSuffix(path, ".md")) {
				failures = append(failures, fmt.Sprintf("%s: the place cited for the %s line %q (%s) has no %q: cite what the file has, or the file that has it", e.Card, kind, clip(cite.Words, 60), path, name))
			}
		}
	}
	return failures, places
}

// vanishedFailures is rule B.
func vanishedFailures(e Edit, removedPlaces []citedPlace) []string {
	after := bodyOf(e.New) + "\n" + strings.Join(e.NewCards, "\n")
	var failures []string
	for _, t := range tokensOf(bodyOf(e.Old)) {
		if occurs(t.token, after) || inCorrected(t.token, e.Report.Corrected) {
			continue
		}
		stated := false
		for _, p := range removedPlaces {
			stated = stated || occurs(t.token, p.text) || strings.Contains(p.path, t.token)
		}
		if !stated {
			failures = append(failures, fmt.Sprintf("%s: %q (on the line %q) is gone and no report line accounts for it: report its line as removed citing a place that states %q, declare it as corrected, or put %q back", e.Card, t.token, clip(strings.TrimSpace(t.line), 70), t.token, t.token))
		}
	}
	return failures
}

func inCorrected(token string, corrected []Cite) bool {
	for _, c := range corrected {
		if strings.Contains(strings.ReplaceAll(c.Words, "`", ""), token) {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
