package main

import (
	"io"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githooks"
)

func TestTheCommandLine(t *testing.T) {
	var out, errs strings.Builder
	m := githooks.Machine{In: strings.NewReader(""), Out: &errs}
	if code := run([]string{"--version"}, &out, m); code != 0 || !strings.HasPrefix(out.String(), "hooks v"+Version+" (efiongs-fomo ") {
		t.Fatalf("--version: status %d, %q", code, out.String())
	}
	for _, args := range [][]string{nil, {"run"}, {"run", "pre-rebase"}, {"off"}} {
		if code := run(args, io.Discard, m); code != 2 {
			t.Errorf("%v: status %d, want 2", args, code)
		}
	}
	errs.Reset()
	if code := run([]string{"on", t.TempDir()}, io.Discard, m); code != 2 || !strings.HasPrefix(errs.String(), "hooks: ") {
		t.Fatalf("on outside a clone: status %d, %q", code, errs.String())
	}
}
