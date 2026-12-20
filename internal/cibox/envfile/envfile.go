// Package envfile writes and reads the dotenv files of a box: its secrets and its settings. The text it writes is read back as the same pairs by the
// computer's reader (internal/secretfile), and a value it cannot write is refused by the key's name, never the value.
package envfile

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Pair is one KEY=VALUE line.
type Pair struct{ Key, Value string }

const lineSeparators = "\n\r\v\f\x1c\x1d\x1e\u0085  "

var trailingComment = regexp.MustCompile(`\s#`)

// Dump is the text of a dotenv file the computer's readers read back as pairs, one line each in order: a value is quoted only when its bare form
// would not survive. A value with a line break or both kinds of quote cannot be written; the refusal names the key, never the value.
func Dump(pairs []Pair) (string, error) {
	var out strings.Builder
	for _, p := range pairs {
		if strings.ContainsAny(p.Value, lineSeparators) {
			return "", fmt.Errorf("%s: the value has a line break or separator character and cannot be written (the value is not shown)", p.Key)
		}
		v := p.Value
		switch {
		case v == strings.TrimSpace(v) && !strings.HasPrefix(v, "'") && !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, "#") && !trailingComment.MatchString(v):
		case !strings.Contains(v, `"`):
			v = `"` + v + `"`
		case !strings.Contains(v, "'"):
			v = "'" + v + "'"
		default:
			return "", fmt.Errorf("%s: the value has both quote marks and cannot be written (the value is not shown)", p.Key)
		}
		fmt.Fprintf(&out, "%s=%s\n", p.Key, v)
	}
	return out.String(), nil
}

var keyLine = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=`)

// Parse reads the pairs of a dotenv text in the order of their first line; source names the file in a refusal (never a line's text). A key given twice
// has its last value.
func Parse(text, source string) ([]Pair, error) {
	values, err := secretfile.Parse(text, source)
	if err != nil {
		return nil, err
	}
	var pairs []Pair
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\ufeff")), "\n") {
		if m := keyLine.FindStringSubmatch(line); m != nil && !strings.HasPrefix(strings.TrimSpace(line), "#") && !seen[m[1]] {
			seen[m[1]] = true
			pairs = append(pairs, Pair{m[1], values[m[1]]})
		}
	}
	return pairs, nil
}

// With is pairs with key set to value: in its place when it is there, else at the end.
func With(pairs []Pair, key, value string) []Pair {
	out := append([]Pair(nil), pairs...)
	for i := range out {
		if out[i].Key == key {
			out[i].Value = value
			return out
		}
	}
	return append(out, Pair{key, value})
}
