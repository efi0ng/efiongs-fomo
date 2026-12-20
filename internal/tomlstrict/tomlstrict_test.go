package tomlstrict_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

type inner struct {
	Size string `toml:"size"`
	Note string `toml:"note" optional:"true"`
}

type doc struct {
	Name  string `toml:"name"`
	Box   inner  `toml:"box"`
	Extra *inner `toml:"extra"`
	Days  []int  `toml:"days" optional:"true"`
}

// A file with a key the type lacks, or without a required key, is refused by that key's name, in any table; optional
// keys and a missing optional table are fine.
func TestAnUnknownOrMissingKeyIsRefusedByName(t *testing.T) {
	cases := map[string]struct{ text, want string }{
		"fine":                     {"name='a'\n[box]\nsize='s'\n", ""},
		"optional table, its keys": {"name='a'\n[box]\nsize='s'\n[extra]\nnote='n'\n", "extra.size is missing"},
		"unknown":                  {"name='a'\nsurprise=1\n[box]\nsize='s'\n", "unknown key surprise"},
		"unknown in a table":       {"name='a'\n[box]\nsize='s'\nsise='x'\n", "unknown key box.sise"},
		"missing":                  {"[box]\nsize='s'\n", "name is missing"},
		"missing in a table":       {"name='a'\n[box]\nnote='n'\n", "box.size is missing"},
		"missing table":            {"name='a'\n", "box is missing"},
	}
	for name, c := range cases {
		err := tomlstrict.Decode(c.text, "box.toml", &doc{})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one naming %q", name, err, c.want)
		}
	}
}
