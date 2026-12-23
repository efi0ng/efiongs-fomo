package mapcaretaker

import (
	"regexp"
	"strings"
)

// offRepo is what the pass marks a claim the clone cannot settle with.
const offRepo = "[off-repo]"

var (
	protectedHeadings = map[string]bool{"invariants": true, "avoid": true, "quality": true}
	protectedWords    = regexp.MustCompile(`(?i)\b(?:never|only|must)\b`) // deliberately broad: a rule line is anything that may be one
	boldLabel         = regexp.MustCompile(`^\s*[*-] \*\*(.+?):?\*\*`)
)

// protectedLines are the lines of a card text that are rules: under a heading or bold item that holds them
// (Invariants, Avoid, Quality), or with the word never, only or must.
func protectedLines(text string) map[string]bool {
	found, heading := map[string]bool{}, ""
	holder := -1 // indent of a bold Avoid-style item: the lines nested under it are rules too
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "#") {
			heading, holder = strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "#"))), -1
		} else if strings.TrimSpace(line) != "" {
			label := boldLabel.FindStringSubmatch(line)
			indent := len(line) - len(strings.TrimLeft(line, " \t"))
			if holder >= 0 && indent <= holder {
				holder = -1
			}
			held := label != nil && protectedHeadings[strings.ToLower(label[1])]
			if held {
				holder = indent
			}
			if protectedHeadings[heading] || held || holder >= 0 || protectedWords.MatchString(line) {
				found[line] = true
			}
		}
	}
	return found
}

// change is a rule line of the old text the edit removed or rewrote; Now is the most alike line of the new text in the
// same changed block, when there is one.
type change struct {
	Was    string
	Now    string
	HasNow bool
}

// block is a run of old lines replaced by a run of new lines.
type block struct{ old, new []string }

// blocks pairs the lines of two texts by their longest common subsequence and returns each run between matches that differs.
func blocks(before, after []string) []block {
	n, m := len(before), len(after)
	table := make([][]int32, n+1)
	for i := range table {
		table[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if before[i] == after[j] {
				table[i][j] = table[i+1][j+1] + 1
			} else {
				table[i][j] = max(table[i+1][j], table[i][j+1])
			}
		}
	}
	var found []block
	i, j, oi, oj := 0, 0, 0, 0
	flush := func() {
		if i > oi || j > oj {
			found = append(found, block{before[oi:i], after[oj:j]})
		}
	}
	for i < n && j < m {
		switch {
		case before[i] == after[j]:
			flush()
			i, j = i+1, j+1
			oi, oj = i, j
		case table[i+1][j] >= table[i][j+1]:
			i++
		default:
			j++
		}
	}
	i, j = n, m
	flush()
	return found
}

// changedRules are the rule lines of old that the edit removed or rewrote, but for a line whose only change is the
// added or removed [off-repo] mark.
func changedRules(old, new string) []change {
	rules := protectedLines(old)
	var found []change
	for _, b := range blocks(strings.Split(old, "\n"), strings.Split(new, "\n")) {
		for _, line := range b.old {
			if !rules[line] {
				continue
			}
			now, ok := closest(line, b.new)
			if !ok || !markOnly(line, now) {
				found = append(found, change{line, now, ok})
			}
		}
	}
	return found
}

// closest is the candidate most like line (at least half alike), by the share of two-letter pieces they have in common.
func closest(line string, candidates []string) (string, bool) {
	best, ratio := "", 0.0
	for _, c := range candidates {
		if r := similarity(line, c); r > ratio {
			best, ratio = c, r
		}
	}
	return best, ratio >= 0.5
}

func similarity(a, b string) float64 {
	pa, pb := pairs(a), pairs(b)
	if len(pa)+len(pb) == 0 {
		return 1
	}
	shared := 0
	for pair, n := range pa {
		shared += min(n, pb[pair])
	}
	return 2 * float64(shared) / float64(count(pa)+count(pb))
}

func pairs(s string) map[string]int {
	runes, found := []rune(s), map[string]int{}
	for i := 0; i+1 < len(runes); i++ {
		found[string(runes[i:i+2])]++
	}
	return found
}

func count(m map[string]int) int {
	total := 0
	for _, n := range m {
		total += n
	}
	return total
}

// markOnly is true when new is old with the [off-repo] mark added or removed and nothing else.
func markOnly(old, new string) bool {
	bare := func(text string) string {
		text = strings.Join(strings.Fields(strings.ReplaceAll(text, offRepo, "")), " ")
		return strings.NewReplacer(" .", ".", " ,", ",").Replace(text)
	}
	return bare(old) == bare(new)
}
