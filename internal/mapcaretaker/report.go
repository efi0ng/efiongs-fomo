package mapcaretaker

import (
	"regexp"
	"strconv"
	"strings"
)

// Cite is one report line's quoted words and the place that settles them.
type Cite struct {
	Words, Where string
}

// Report is what one card's report lines say. Lines for other cards are ignored.
type Report struct {
	Removed, Corrected []Cite
	Simplified         int
}

// Grammar reads the report lines of a project whose cards are in one folder.
type Grammar struct {
	removed, corrected, simplified, verdict *regexp.Regexp
}

// NewGrammar is the grammar for lines naming a card as `<cardDir>/<name>.md`, in backticks or not:
//
//	<card>: removed - "<first words>" - <where the fact lives>
//	<card>: corrected - "<old words>" - <code place that contradicts them>
//	<card>: simplified - <N> lines
//	<card>: reviewed in full | not finished[ - <why>]
func NewGrammar(cardDir string) Grammar {
	card := "`?(" + regexp.QuoteMeta(cardDir) + "/[^\\s:`]+\\.md)"
	return Grammar{
		removed:    regexp.MustCompile("^" + card + `: removed - "(.*?)" - (.+)$`),
		corrected:  regexp.MustCompile("^" + card + `: corrected - "(.*?)" - (.+)$`),
		simplified: regexp.MustCompile("^" + card + `: simplified - (\d+) lines?` + "`?$"),
		verdict:    regexp.MustCompile("^" + card + `: (reviewed in full|not finished(?: - (.+?))?)` + "`?$"),
	}
}

// Parse reads the lines of text that are about card (a path), in order.
func (g Grammar) Parse(text, card string) Report {
	var r Report
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if m := g.removed.FindStringSubmatch(line); m != nil && m[1] == card {
			r.Removed = append(r.Removed, Cite{m[2], whereOf(m[3])})
		} else if m := g.corrected.FindStringSubmatch(line); m != nil && m[1] == card {
			r.Corrected = append(r.Corrected, Cite{m[2], whereOf(m[3])})
		} else if m := g.simplified.FindStringSubmatch(line); m != nil && m[1] == card {
			n, _ := strconv.Atoi(m[2])
			r.Simplified += n
		}
	}
	return r
}

// whereOf is a report line's place: a line wholly wrapped in backticks ends with the wrapper's, which is not the place's.
func whereOf(text string) string {
	if strings.HasSuffix(text, "`") && strings.Count(text, "`")%2 == 1 {
		return strings.TrimRight(text[:len(text)-1], " \t")
	}
	return text
}

// NoVerdict is the reason of a card the closing lines say nothing about.
const NoVerdict = "the pass gave no verdict line for it"

// Verdicts reads the closing lines of the pass's last message: as many non-empty lines as there are cards, a code fence
// around them ignored. It gives "" for a card whose line says `reviewed in full`, else why it is not finished. Nothing
// is guessed: no line is never `reviewed in full`, and an earlier line never counts.
func (g Grammar) Verdicts(message string, cards []string) map[string]string {
	var lines []string
	for _, line := range strings.Split(message, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "```") {
			lines = append(lines, line)
		}
	}
	if len(lines) > len(cards) {
		lines = lines[len(lines)-len(cards):]
	}
	found := map[string]string{}
	for i := len(lines) - 1; i >= 0; i-- {
		m := g.verdict.FindStringSubmatch(lines[i])
		if m == nil || !contains(cards, m[1]) {
			continue
		}
		if _, seen := found[m[1]]; seen {
			continue
		}
		switch {
		case m[2] == "reviewed in full":
			found[m[1]] = ""
		case m[3] != "":
			found[m[1]] = m[3]
		default:
			found[m[1]] = "no reason given"
		}
	}
	for _, card := range cards {
		if _, ok := found[card]; !ok {
			found[card] = NoVerdict
		}
	}
	return found
}

func contains(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}
