package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWordsCountsTheBodyAndACardOverTheLimitIsStillAnAnswer(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/map/a.md", "---\r\npaths:\r\n  - cmd/a\r\n---\r\n# A\r\n\r\n* one `two three` [off-repo]\r\n")
	var out, errs bytes.Buffer
	if code := run([]string{"words", "--root", root, "--limit", "3", "docs/map/a.md"}, &out, &errs); code != 0 || out.String() != "docs/map/a.md 7 3\n" {
		t.Fatalf("over the limit: %d %q %q", code, out.String(), errs.String())
	}
	out.Reset()
	code := run([]string{"words", "--root", root, "docs/map/gone.md", "docs/map/a.md"}, &out, &errs)
	if code != 1 || out.String() != "docs/map/a.md 7 6000\n" || !strings.Contains(errs.String(), "docs/map/gone.md") {
		t.Fatalf("unreadable: %d %q %q", code, out.String(), errs.String())
	}
}
