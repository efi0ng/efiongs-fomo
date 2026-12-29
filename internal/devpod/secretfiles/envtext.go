package secretfiles

import (
	"regexp"
	"strings"
)

// line is one KEY=VALUE line of an env-format file: Raw is the text after the "=" exactly as written (quotes kept), so a
// renamed line is sent as it was.
type line struct{ Key, Raw string }

var lineRe = regexp.MustCompile(`^(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$`)

// parse reads the lines of an env-format file; blank lines, comments and anything else are left out.
func parse(text string) []line {
	var out []line
	// A byte-order mark is not part of the first key: the Factory's own lookup (internal/secretfile) accepts such a file.
	for _, l := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		l = strings.TrimSpace(l)
		if m := lineRe.FindStringSubmatch(l); m != nil && !strings.HasPrefix(l, "#") {
			out = append(out, line{m[1], strings.TrimSpace(m[2])})
		}
	}
	return out
}

// value is what a line's text says: without its quotes, and a trailing comment of an unquoted value.
func value(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return unescape.Replace(raw[1 : len(raw)-1])
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1]
	}
	if i := strings.Index(raw, " #"); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

var plain = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]*$`)

// quote is a value as the text after "=", quoted when it holds anything a reader of the file would take for syntax.
func quote(v string) string {
	if plain.MatchString(v) {
		return v
	}
	return `"` + escape.Replace(v) + `"`
}

// Lookup is the value of the named key in env-format text, and whether the key is there.
func Lookup(text, key string) (string, bool) {
	for _, l := range parse(text) {
		if l.Key == key {
			return value(l.Raw), true
		}
	}
	return "", false
}

// escape and unescape are the double-quote rules of a dotenv or sh reader: a backslash and a quote are escaped.
var (
	escape   = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	unescape = strings.NewReplacer(`\\`, `\`, `\"`, `"`)
)
