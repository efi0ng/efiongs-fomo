package prmarker_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// Claim: a run on the pod's OpenCode says which version ran and why in the comment and the one line, and npm's words,
// which may hold anything, stay out of the public comment.
func TestARunOnAnotherOpenCodeSaysSoWithoutNpmsWords(t *testing.T) {
	r := result.Result{Ran: true, HarnessVersion: "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: npm error <private>"}
	want := "OpenCode 2.6.6 ran, not the pinned 2.6.7, which could not be installed"
	comment := prmarker.Marker{Name: "fomo-review"}.Comment(r)
	if !strings.Contains(comment, want) || strings.Contains(comment, "<private>") || !strings.Contains(r.Summary(), want) {
		t.Errorf("comment %q\nsummary %q", comment, r.Summary())
	}
	r.HarnessVersion = "opencode v2.6.7"
	if strings.Contains(r.Summary()+prmarker.Marker{Name: "fomo-review"}.Comment(r), "pinned") {
		t.Error("a run on the pinned version says it fell back")
	}
}
