package suite

import (
	"encoding/json"
	"testing"
)

// The cause the quality tool gives a red run is a list, [kind, detail]: the issue says it as the Python wrote it, with
// the quote rules of its repr, and says nothing for a value Python counts as empty.
func TestACauseThatIsAListIsToldAsPythonTellsIt(t *testing.T) {
	for in, want := range map[string]string{
		`"a timeout"`:                         "a timeout",
		`null`:                                "",
		`""`:                                  "",
		`[]`:                                  "",
		`false`:                               "",
		`0`:                                   "",
		`["unclassified", "no rule matched"]`: "['unclassified', 'no rule matched']",
		`["it's", "say \"x\""]`:               `["it's", 'say "x"']`,
		`["both ' and \"", "tab\there", "back\\slash"]`: `['both \' and "', 'tab\there', 'back\\slash']`,
		`["caf\u00e9", "\u0001", "\u200b"]`:             "['caf\u00e9', '" + `\x01` + "', '" + `\u200b` + "']",
		`[1, true, null, ["x"]]`:                        "[1, True, None, ['x']]",
		`7`:                                             "7",
		`{"k": "v"}`:                                    `{"k": "v"}`,
	} {
		if got := causeText(json.RawMessage(in)); got != want {
			t.Errorf("cause %s: %q, want %q", in, got, want)
		}
	}
}
