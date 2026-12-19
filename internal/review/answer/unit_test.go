package answer

import (
	"bytes"
	"strings"
	"testing"
)

func TestTemplateOfReadsTheFirstFencedBlockUnderTheHeading(t *testing.T) {
	for name, tc := range map[string]struct {
		text, want string
		ok         bool
	}{
		"plain":            {"## H\n\n```\nbody\nmore\n```\n", "body\nmore\n", true},
		"a longer fence":   {"## H\n````text\nsee ```\ninside\n```\n````\n", "see ```\ninside\n```\n", true},
		"an earlier block": {"```\nnot this\n```\n## H\n```\nthis\n```\n", "this\n", true},
		"not closed":       {"## H\n```\nbody\n", "", false},
		"no heading":       {"```\nbody\n```\n", "", false},
		"a heading after":  {"## H\nno block here\n## Next\n```\nx\n```\n", "x\n", true}, // the first block after the heading, as the project wrote it
	} {
		got, ok := templateOf(tc.text, "## H")
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q, %v", name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestAKeySplitAcrossWritesIsStillRemoved(t *testing.T) {
	secrets := new(secretSet)
	secrets.add("sk-0123456789-abcdef")
	var out bytes.Buffer
	w := &lineWriter{out: &out, secrets: secrets}
	for _, part := range []string{"the key sk-01234", "56789-abc", "def ends\nnext line no newline"} {
		_, _ = w.Write([]byte(part))
	}
	_ = w.Flush()
	if got := out.String(); strings.Contains(got, "0123") || got != "the key [key removed] ends\nnext line no newline" {
		t.Errorf("output %q", got)
	}
}

func TestAPlanWithNoStepsSaysSo(t *testing.T) {
	_, steps, err := planTexts(textPlans(`{"description":"d","children":{"nodes":[{"identifier":"A-2","title":"Not a step"}]}}`), plan)
	if err != nil || steps != "(the plan has no steps)" {
		t.Errorf("steps %q, %v", steps, err)
	}
	if _, _, err := planTexts(textPlans(`{}`), "no-key-here"); err == nil || err.Error() != reasonSlug {
		t.Errorf("err %v", err)
	}
}

func TestTheRecordGoesWhereTheRepositorysOwnStorePrefixSaysBelowTheBucketFolder(t *testing.T) {
	for configured, want := range map[string]string{"ci-logs/catching": "catching", "ci-logs/a/b/": "a/b", "": "catching", "elsewhere/x": "catching", "ci-logs/": "catching"} {
		if got := recordPrefix(configured); got != want {
			t.Errorf("%q: %q, want %q", configured, got, want)
		}
	}
}
