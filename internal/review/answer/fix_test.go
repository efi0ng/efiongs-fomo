package answer

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// What GitHub or the tool says in an error is cleaned like every other line: a key in it is not logged.
func TestAnErrorOfTheRecheckIsLoggedWithoutTheKeys(t *testing.T) {
	w := one(t)
	w.onLinear = func() { w.hub().pullErr = errors.New("request failed: " + modelK) }
	w.do()
	if !strings.Contains(w.everythingSaid(), "could not be read again") || strings.Contains(w.everythingSaid(), modelK) {
		t.Fatalf("said %q", w.said)
	}
}

// A request edited after it was read is not run on the prompts built from it.
func TestARequestEditedBeforeTheRunIsNotRunOnTheOldPrompts(t *testing.T) {
	w := one(t)
	w.onLinear = func() {
		comments := w.hub().comments[7]
		comments[0].Body = marked().RequestText("acme-8-other", head('a'))
		w.onLinear = nil
	}
	w.do()
	if len(w.reviews) != 0 || !strings.Contains(w.everythingSaid(), "was edited") {
		t.Fatalf("ran %d times; said %q", len(w.reviews), w.said)
	}
}

// Two heads that share their first seven characters are two runs, not one.
func TestTwoHeadsWithOneShortFormAreTwoRuns(t *testing.T) {
	w := one(t)
	w.do()
	other := "aaaaaaa" + strings.Repeat("b", 33)
	w.hub().pulls[0].Head.SHA = other
	w.hub().startedRequest(plan, other)
	w.do()
	if len(w.reviews) != 2 {
		t.Fatalf("the review ran %d times; said %q", len(w.reviews), w.said)
	}
}

// The prompts hold the progress link: none is left once the job is done, whether it ran or not.
func TestThePromptsAreRemovedWhenTheJobIsDone(t *testing.T) {
	for name, code := range map[string]int{"ran": 0, "refused": 3} {
		w := one(t)
		w.code = code
		if code != 0 {
			w.writes = func(*world, map[string]string) *result.Result { return nil }
		}
		w.do()
		if _, err := os.Stat(w.job.promptFolder(head('a'))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the prompts are still there (%v)", name, err)
		}
	}
}
