package mapcaretaker

import (
	"strings"
	"testing"
)

// A bullet that only introduces nested ones is a line of its own to the check, so the second pass is told its number:
// a pass that counted without it was a line short and the check refused the whole list.
func TestTheSecondPassIsToldTheNumberOfALineThatOnlyIntroducesNestedOnes(t *testing.T) {
	body := "## Quality\n* **Invariants:**\n  * First rule of the list.\n  * The daily suite:\n    * runs as a job on one two three four five six\n  * Last rule.\n"
	got := numberedLines(body)
	for _, want := range []string{"1. First rule of the list.\n", "2. The daily suite:\n", "3. runs as a job on one two three ...\n", "4. Last rule.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("numbered lines lack %q:\n%s", want, got)
		}
	}
	if numberedLines("## Quality\n* **What matters most:** x\n") != "" {
		t.Error("a card with no list gets no numbered lines")
	}
}
