package start

import (
	"fmt"
	"regexp"
	"strings"
)

// pair is one KEY=VALUE line to write.
type pair struct{ key, value string }

const lineSeparators = "\n\r\v\f\x1c\x1d\x1e\u0085  "

var trailingComment = regexp.MustCompile(`\s#`)

// dump is the text of a dotenv file the computer's readers read back as pairs, one line each in order: a value is quoted only when its bare form
// would not survive. A value with a line break or both kinds of quote cannot be written; the refusal names the key, never the value.
func dump(pairs []pair) (string, error) {
	var out strings.Builder
	for _, p := range pairs {
		if strings.ContainsAny(p.value, lineSeparators) {
			return "", fmt.Errorf("%s: the value has a line break or separator character and cannot be written (the value is not shown)", p.key)
		}
		v := p.value
		switch {
		case v == strings.TrimSpace(v) && !strings.HasPrefix(v, "'") && !strings.HasPrefix(v, `"`) && !strings.HasPrefix(v, "#") && !trailingComment.MatchString(v):
		case !strings.Contains(v, `"`):
			v = `"` + v + `"`
		case !strings.Contains(v, "'"):
			v = "'" + v + "'"
		default:
			return "", fmt.Errorf("%s: the value has both quote marks and cannot be written (the value is not shown)", p.key)
		}
		fmt.Fprintf(&out, "%s=%s\n", p.key, v)
	}
	return out.String(), nil
}
