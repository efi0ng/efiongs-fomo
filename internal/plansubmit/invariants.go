package plansubmit

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cardtext"
)

// InvariantsSection is the heading of the part of the PR report that quotes each new or changed card invariant.
const InvariantsSection = "Invariants, as on the cards"

var sectionHeading = regexp.MustCompile(`^(#{1,6})[ \t]+` + regexp.QuoteMeta(InvariantsSection) + `[ \t]*$`)
var anyHeading = regexp.MustCompile(`^(#{1,6})[ \t]`)

// ChangedInvariants are the invariants the cards at root hold now that the cards at base (a commit: the fork point) do not hold word for word
// (added, or changed in the same card), as "<card>: <invariant>".
func ChangedInvariants(root, base string) ([]string, error) {
	now, err := cardtext.Read(root, "")
	if err != nil {
		return nil, err
	}
	before, err := cardtext.Read(root, base)
	if err != nil {
		return nil, err
	}
	had := map[string]map[string]bool{}
	for _, card := range before {
		had[card.Name] = map[string]bool{}
		for _, inv := range cardtext.Invariants(card.Text) {
			had[card.Name][squash(inv)] = true
		}
	}
	changed := []string{}
	for _, card := range now {
		for _, inv := range cardtext.Invariants(card.Text) {
			if !had[card.Name][squash(inv)] {
				changed = append(changed, card.Name+": "+inv)
			}
		}
	}
	return changed, nil
}

// MissingFromReview names each of changed ("<card>: <invariant>") that the review text's section `Invariants, as on the
// cards` does not quote word for word (line breaks, runs of spaces and a leading `>` aside).
func MissingFromReview(changed []string, review string) []string {
	section := squash(reviewSection(review))
	missing := []string{}
	for _, entry := range changed {
		_, inv, _ := strings.Cut(entry, ": ")
		if !strings.Contains(section, squash(inv)) {
			missing = append(missing, entry)
		}
	}
	return missing
}

// Refusal is the message for invariants the review file does not quote.
func Refusal(missing []string) string {
	lines := []string{fmt.Sprintf("the review file's section %q must quote, word for word, each card invariant this branch adds or changes; missing:", InvariantsSection)}
	for _, m := range missing {
		lines = append(lines, "  "+m)
	}
	return strings.Join(lines, "\n")
}

// reviewSection is the text under the section's heading up to the next heading of its level or above, "" when there is none.
func reviewSection(review string) string {
	var out []string
	level := 0
	for _, line := range strings.Split(strings.ReplaceAll(review, "\r\n", "\n"), "\n") {
		if m := sectionHeading.FindStringSubmatch(line); m != nil && level == 0 {
			level = len(m[1])
			continue
		}
		if level > 0 {
			if m := anyHeading.FindStringSubmatch(line); m != nil && len(m[1]) <= level {
				break
			}
			out = append(out, strings.TrimLeft(line, "> \t"))
		}
	}
	return strings.Join(out, "\n")
}

// squash is text with each run of white space as one space.
func squash(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
