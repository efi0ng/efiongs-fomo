package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The decision blocks of the package's invariant-audit-prompt.md, one per rule of a card's invariant list:
//
//	3b. <first eight words of the rule>...
//	decision: COVERED | BEHAVIOUR | RECORDED | NO-IMPACT | KEEP
//	risk: ...
//	because: ...
//	text: ...
//	move: ...

// decision is one block: the rule it is about (line number from 1, as on the card, and the letter of a line that
// holds several rules) and its fields.
type decision struct {
	line    int
	letter  string
	words   string // the header's first words of the rule, without the closing "..."
	decided string // the decision, as written
	fields  map[string]string
}

func (d decision) label() string { return strconv.Itoa(d.line) + d.letter }

var (
	blockRe  = regexp.MustCompile(`^(\d+)([a-z]?)\.[ \t]*(.*)$`)
	fieldRe  = regexp.MustCompile(`^(decision|risk|because|text|move):[ \t]*(.*)$`)
	fenceRe  = regexp.MustCompile("^```\\w*$")
	ellipsis = strings.NewReplacer("...", "", "…", "")
)

// parseDecisions reads the blocks. A wrapped field continues on the next lines. Anything before the first block that is
// not blank, and a header number that is not one, make the file unreadable.
func parseDecisions(text string) ([]decision, error) {
	var found []decision
	var last string
	for n, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if m := blockRe.FindStringSubmatch(line); m != nil {
			number, err := strconv.Atoi(m[1])
			if err != nil || number < 1 {
				return nil, fmt.Errorf("line %d: %q is not a rule number", n+1, m[1])
			}
			found = append(found, decision{line: number, letter: m[2], words: strings.TrimSpace(ellipsis.Replace(m[3])), fields: map[string]string{}})
			last = ""
			continue
		}
		if line == "" || fenceRe.MatchString(line) {
			continue
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("line %d: text before the first decision block", n+1)
		}
		current := &found[len(found)-1]
		if m := fieldRe.FindStringSubmatch(line); m != nil {
			last = m[1]
			current.fields[last] = m[2]
		} else if last != "" {
			current.fields[last] += " " + line
		} else {
			return nil, fmt.Errorf("line %d: text between a block's header and its first field", n+1)
		}
	}
	for i := range found {
		found[i].decided = strings.TrimSpace(found[i].fields["decision"])
	}
	return found, nil
}

// arrange groups the decisions by the card's line (1 to lines) and names what makes the file unusable as a whole: a
// rule with no decision or two, a line the card does not have, a line decided both whole and by letters, letters
// that skip.
func arrange(found []decision, lines int) (map[int][]decision, []string) {
	byLine := map[int][]decision{}
	seen := map[string]bool{}
	problems := []string{}
	for _, d := range found {
		switch {
		case d.line > lines:
			problems = append(problems, fmt.Sprintf("rule %s: the card has %d invariant line(s)", d.label(), lines))
		case seen[d.label()]:
			problems = append(problems, fmt.Sprintf("rule %s: has two decisions", d.label()))
		default:
			seen[d.label()] = true
			byLine[d.line] = append(byLine[d.line], d)
		}
	}
	for line := 1; line <= lines; line++ {
		group := byLine[line]
		sort.SliceStable(group, func(i, j int) bool { return group[i].letter < group[j].letter })
		switch {
		case len(group) == 0:
			problems = append(problems, fmt.Sprintf("rule %d: has no decision", line))
		case group[0].letter == "" && len(group) > 1:
			problems = append(problems, fmt.Sprintf("rule %d: decided both whole and by letters", line))
		default:
			for i, d := range group {
				if d.letter != "" && d.letter != string(rune('a'+i)) {
					problems = append(problems, fmt.Sprintf("rule %d%c: has no decision (letters run a, b, c without a gap)", line, 'a'+i))
					break
				}
			}
		}
	}
	return byLine, problems
}
