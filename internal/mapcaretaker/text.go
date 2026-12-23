package mapcaretaker

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	frontMatter = regexp.MustCompile(`(?s)\A---\n.*?\n---\n`)
	backticked  = regexp.MustCompile("`([^`\n]+)`")
	bracketed   = regexp.MustCompile(`\[([^\]\n]+)\]`)
	digitRun    = regexp.MustCompile(`\d+`)
	filePlace   = regexp.MustCompile(`\w[\w./-]*\.(?:py|md|toml|ps1|go|json|ya?ml|txt|sh|js|ts|html|css|cfg|ini|env)\b`)
	pieceBreak  = regexp.MustCompile(`\.\.\.|…`)
)

func bodyOf(text string) string { return frontMatter.ReplaceAllString(text, "") }

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// plain is text without backticks and emphasis marks, spaces collapsed, lower case: how quoted words are compared.
func plain(text string) string {
	text = strings.NewReplacer("`", "", "*", "").Replace(strings.ToLower(text))
	return strings.Join(strings.Fields(text), " ")
}

// quotedIn is true when the quoted words occur in line. A quote with ... matches when each piece occurs, in order.
func quotedIn(quoted, line string) bool {
	text, at, any := plain(line), 0, false
	for _, piece := range pieceBreak.Split(quoted, -1) {
		if piece = plain(piece); piece == "" {
			continue
		}
		any = true
		i := strings.Index(text[at:], piece)
		if i < 0 {
			return false
		}
		at += i + len(piece)
	}
	return any
}

type token struct{ token, line string }

// tokensOf are the backticked spans of body and its numbers of two or more digits outside backticks, each with the
// first line it is on, in order.
func tokensOf(body string) []token {
	var found []token
	seen := map[string]bool{}
	add := func(t, line string) {
		if !seen[t] {
			seen[t] = true
			found = append(found, token{t, line})
		}
	}
	for _, line := range strings.Split(body, "\n") {
		for _, m := range backticked.FindAllStringSubmatch(line, -1) {
			add(m[1], line)
		}
		for _, n := range numbersIn(backticked.ReplaceAllString(line, "")) {
			add(n, line)
		}
	}
	return found
}

// numbersIn are the whole numbers of two or more digits in text: not part of a word, a decimal or a thousands group.
func numbersIn(text string) []string {
	var found []string
	for _, at := range digitRun.FindAllStringIndex(text, -1) {
		if at[1]-at[0] >= 2 && standsAlone(text, at[0], at[1]) {
			found = append(found, text[at[0]:at[1]])
		}
	}
	return found
}

func standsAlone(text string, from, to int) bool {
	if from > 0 {
		if r := []rune(text[:from]); isWord(r[len(r)-1]) || r[len(r)-1] == '.' || r[len(r)-1] == ',' {
			return false
		}
	}
	if to < len(text) {
		if r := []rune(text[to:]); isWord(r[0]) {
			return false
		}
	}
	return true
}

// occurs finds a number as a word, a backticked name as a plain substring.
func occurs(token, text string) bool {
	if strings.Trim(token, "0123456789") != "" {
		return strings.Contains(text, token)
	}
	for from := 0; ; {
		i := strings.Index(text[from:], token)
		if i < 0 {
			return false
		}
		start := from + i
		if standsAlone(text, start, start+len(token)) {
			return true
		}
		from = start + 1
	}
}

// placeOf is the first path-like word of a where: a file name with a known extension.
func placeOf(where string) (string, bool) {
	found := filePlace.FindString(strings.ReplaceAll(where, "`", " "))
	return strings.TrimRight(found, "."), found != ""
}

// namesIn are the names a where gives besides its file: in backticks or square brackets (a link's text is not one).
func namesIn(where, path string) []string {
	var names []string
	add := func(name string) {
		if name = strings.TrimSpace(name); name != "" && name != path {
			names = append(names, strings.TrimSuffix(name, "()"))
		}
	}
	for _, m := range backticked.FindAllStringSubmatch(where, -1) {
		add(m[1])
	}
	for _, at := range bracketed.FindAllStringSubmatchIndex(where, -1) {
		if !strings.HasPrefix(where[at[1]:], "(") {
			add(where[at[2]:at[3]])
		}
	}
	return names
}

// hasName is true when name is in text (case-insensitive, its last dotted part too); in a card, in a heading or bold label.
func hasName(text, name string, markdown bool) bool {
	if markdown {
		var kept []string
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") || strings.Contains(line, "**") {
				kept = append(kept, line)
			}
		}
		text = strings.Join(kept, "\n")
	}
	text, name = strings.ToLower(text), strings.ToLower(name)
	last := name[strings.LastIndex(name, ".")+1:]
	return strings.Contains(text, name) || (last != "" && strings.Contains(text, last))
}
