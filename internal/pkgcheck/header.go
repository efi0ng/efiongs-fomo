package pkgcheck

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A header must parse as YAML: Claude Code drops an agent or skill whose front matter does not, without a word (an
// unquoted `Tests: +A -R` in a description hid the step executor). No YAML library is used: this checks the subset
// these headers use.
//
//   - each line is `key: value`, or `key: >` / `key: |` followed by indented block-scalar lines;
//   - a key with no value opens a map: the more-indented `key: value` lines after it, at any depth;
//   - a key is plain or quoted ("git log*": allow);
//   - a plain (unquoted) value holds no `: ` and no ` #`, does not end with `:`, and does not start with a YAML
//     indicator character (- ? : , [ ] { } # & * ! | > ' " % @ and backtick);
//   - a quoted value is well formed: '...' with inner quotes doubled, or "..." with backslash escapes.

const (
	singleQuoted = `'(?:[^']|'')*'`
	doubleQuoted = `"(?:[^"\\]|\\.)*"`
)

var (
	keyLine    = regexp.MustCompile(`^( *)([A-Za-z_][\w-]*|` + singleQuoted + `|` + doubleQuoted + `):(?: (.*))?$`)
	blockStart = regexp.MustCompile(`^[>|][+-]?$`)
	singleOnly = regexp.MustCompile(`^` + singleQuoted + `$`)
	doubleOnly = regexp.MustCompile(`^` + doubleQuoted + `$`)
)

const indicators = "-?:,[]{}#&*!|>'\"%@`"

// valueProblem is what is wrong with a value, or "".
func valueProblem(value string) string {
	switch first := value[0]; {
	case first == '\'' || first == '"':
		quoted := singleOnly
		if first == '"' {
			quoted = doubleOnly
		}
		if quoted.MatchString(value) {
			return ""
		}
		return fmt.Sprintf("badly quoted %[1]c...%[1]c value", first)
	case strings.IndexByte(indicators, first) >= 0:
		return fmt.Sprintf("plain value starts with %q; quote it", first)
	case strings.Contains(value, ": ") || strings.HasSuffix(value, ":"):
		return "plain value holds ': '; quote it"
	case strings.Contains(value, " #"):
		return "plain value holds ' #' (a comment); quote it"
	}
	return ""
}

// headerProblems checks the header lines of a file (the lines between its two "---" lines) and that the top-level keys
// in required are there. A line number counts from the opening "---" as line 1.
func headerProblems(head []string, required ...string) []string {
	var problems []string
	topKeys := map[string]bool{}
	var levels []int            // indents of the open maps, outermost first
	blockIndent := -1           // indent of the key whose block scalar we are inside
	openerLine, opener := 0, "" // a key with no value, waiting for its map
	for i, line := range head {
		n := i + 2
		if blockIndent >= 0 && (strings.TrimSpace(line) == "" || len(line)-len(strings.TrimLeft(line, " ")) > blockIndent) {
			continue
		}
		blockIndent = -1
		match := keyLine.FindStringSubmatch(line)
		if match == nil {
			problems = append(problems, fmt.Sprintf("line %d: not 'key: value': %q", n, line))
			continue
		}
		indent, key, value := len(match[1]), match[2], strings.TrimSpace(match[3])
		switch {
		case opener != "" && indent <= levels[len(levels)-1]:
			problems = append(problems, fmt.Sprintf("line %d: no value and no nested lines: %q", openerLine, opener))
		case opener == "" && len(levels) > 0 && indent > levels[len(levels)-1]:
			problems = append(problems, fmt.Sprintf("line %d: indented under a key that has a value: %q", n, line))
			continue
		}
		if opener != "" && indent > levels[len(levels)-1] {
			levels = append(levels, indent)
		}
		for len(levels) > 0 && indent < levels[len(levels)-1] {
			levels = levels[:len(levels)-1]
		}
		if len(levels) == 0 || indent != levels[len(levels)-1] {
			if len(levels) > 0 || indent > 0 {
				problems = append(problems, fmt.Sprintf("line %d: indentation matches no open map: %q", n, line))
				continue
			}
			levels = append(levels, 0)
		}
		opener = ""
		if indent == 0 {
			topKeys[key] = true
		}
		if value == "" {
			openerLine, opener = n, line
			continue
		}
		if blockStart.MatchString(value) {
			blockIndent = indent
		} else if problem := valueProblem(value); problem != "" {
			problems = append(problems, fmt.Sprintf("line %d: %s: %q", n, problem, line))
		}
	}
	if opener != "" {
		problems = append(problems, fmt.Sprintf("line %d: no value and no nested lines: %q", openerLine, opener))
	}
	for _, key := range required {
		if !topKeys[key] {
			problems = append(problems, fmt.Sprintf("missing %q", key))
		}
	}
	return slices.Clip(problems)
}
