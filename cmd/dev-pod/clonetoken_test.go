package main

import (
	"context"
	"strings"
	"testing"
)

// With no App settings the clone is anonymous, and the reason is said once, naming the folder, so a private repository's failed
// clone is not left with only git's message.
func TestAnonymousClonesSayWhyOnce(t *testing.T) {
	dir := t.TempDir()
	var said []string
	tok := cloneTokenFrom(dir, nil, dir, func(s string) { said = append(said, s) })
	for range 2 {
		if token, err := tok(context.Background(), "owner/name"); token != "" || err != nil {
			t.Fatalf("%q, %v", token, err)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "clones are anonymous") || !strings.Contains(said[0], dir) {
		t.Fatalf("said %q", said)
	}
}
