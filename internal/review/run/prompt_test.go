package run

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// The guide is not in the pod: the appended text alone must give the reviewer the key and the line's form.
func TestTheHarnessIsToldOfLeftOutAndItsLineForm(t *testing.T) {
	footer := writerFooter("findings.json", []config.Test{{Dir: "catch", Format: config.FormatGoTest}})
	for _, want := range []string{`"left_out"`, "Finding: <what> | impact <level>: <why> | likelihood <level>: <why> | proof: <reference, none, or failed: why> | done: <fixed in commit, reported, asked, or left>"} {
		if !strings.Contains(footer, want) {
			t.Errorf("the appended text lacks %q", want)
		}
	}
}
