package pages

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Kinds are the page types that can be published.
var kinds = []string{".html", ".md"}

var (
	// No trailing dot: Windows drops it, so the page would not be where its link says.
	part = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9_-])?$`)
	// Windows device names are refused on every system, so a page made here opens there.
	reserved = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\..*)?$`)
	// An issue key (`ABC-12`) names its team: its pages go under that team's folder from any checkout.
	issueKey = regexp.MustCompile(`^([A-Z][A-Z0-9]*)-[0-9]+$`)
)

func onlyKinds() string { return strings.Join(kinds, " and ") }

func hasKind(name string) bool {
	lower := strings.ToLower(name)
	for _, k := range kinds {
		if strings.HasSuffix(lower, k) {
			return true
		}
	}
	return false
}

// ParseName splits `ISSUE/NAME.ext` (or just `ISSUE` when not whole) and refuses anything that leaves its folder.
func ParseName(text string, whole bool) ([]string, error) {
	parts := strings.Split(text, "/")
	want, shape := 1, "ISSUE"
	if whole {
		want, shape = 2, "ISSUE/NAME.html"
	}
	ok := len(parts) == want
	for _, p := range parts {
		ok = ok && part.MatchString(p)
	}
	if !ok {
		return nil, RequestError(fmt.Sprintf("bad name %s: use %s, letters, digits, . _ - only", pyRepr(text), shape))
	}
	for _, p := range parts {
		if reserved.MatchString(p) {
			return nil, RequestError(fmt.Sprintf("bad name %s: a Windows device name (CON, NUL, COM1 ...) cannot be a file or folder name", pyRepr(text)))
		}
	}
	if whole && !hasKind(parts[1]) {
		return nil, RequestError(fmt.Sprintf("%s: only %s pages", pyRepr(parts[1]), onlyKinds()))
	}
	return parts, nil
}

// teamOf is the team folder: the issue key's team, else the settings file's `team`.
func teamOf(s *Settings, issue string) (string, error) {
	key := issueKey.FindStringSubmatch(issue)
	if key == nil {
		return s.Team, nil
	}
	if reserved.MatchString(key[1]) {
		return "", RequestError(fmt.Sprintf("bad name %s: its team %s is a Windows device name", pyRepr(issue), pyRepr(key[1])))
	}
	return key[1], nil
}

func link(s *Settings, team, issue, name string) string {
	return s.Base + "/" + team + "/" + issue + "/" + name
}

// pyRepr quotes text as Python's repr does, so a refusal reads as it always has.
func pyRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f || unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}
