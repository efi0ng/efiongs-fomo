package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

type commits struct {
	messages []string
	err      error
	asked    int
}

func (c *commits) read(context.Context, int) ([]string, error) {
	c.asked++
	return c.messages, c.err
}

func pr(number int, head string) githubapp.Pull {
	var p githubapp.Pull
	p.Number, p.Head.SHA = number, head
	return p
}

func TestOnlyACardReviewedLineTurnsAPullRequestBackOnceAndProseAboutOneDoesNot(t *testing.T) {
	c := &commits{messages: []string{"Plan step\n\nPart of X-1", "Cards\n\nCard-reviewed: docs/map/a.md"}}
	review := &CardReview{Commits: c.read}
	held, err := review.Prepare(context.Background(), pr(5, sha('a')))
	if err != nil || held == nil || held.Status != "turned_back" || held.Message != CardTurnedBack {
		t.Fatalf("held %+v err %v", held, err)
	}
	judged := &CardReview{Commits: (&commits{messages: []string{"Cards\n\nCard-invariants-judged: docs/map/a.md"}}).read}
	if held, _ := judged.Prepare(context.Background(), pr(9, sha('d'))); held == nil || held.Status != "turned_back" {
		t.Errorf("a Card-invariants-judged line is the audit's too: %+v", held)
	}
	if again, _ := review.Prepare(context.Background(), pr(5, sha('a'))); again == nil || again.Status != "turned_back" || c.asked != 1 {
		t.Errorf("the commits are read once for a head: asked %d", c.asked)
	}
	prose := &CardReview{Commits: (&commits{messages: []string{"Say that a Card-reviewed: line is the audit's, and\nthat Card-reviewed: two words is prose\n\nPart of X-2", "Card-reviewed:\n"}}).read}
	if held, err := prose.Prepare(context.Background(), pr(6, sha('b'))); held != nil || err != nil {
		t.Errorf("prose turned a pull request back: %+v %v", held, err)
	}
	if held, _ := review.Prepare(context.Background(), pr(5, sha('c'))); held == nil || held.Status != "turned_back" || c.asked != 2 {
		t.Errorf("a new head is read again: %+v, asked %d", held, c.asked)
	}
}

func TestCommitsThatCannotBeReadDeferThePullRequestAndAreReadAgainNextPass(t *testing.T) {
	c := &commits{err: errors.New("GitHub is down")}
	review := &CardReview{Commits: c.read}
	held, err := review.Prepare(context.Background(), pr(5, sha('a')))
	if err != nil || held == nil || held.Status != "deferred" {
		t.Fatalf("held %+v err %v: an error must not fail the pass", held, err)
	}
	c.err, c.messages = nil, []string{"Card-reviewed: docs/map/a.md"}
	if held, _ := review.Prepare(context.Background(), pr(5, sha('a'))); held == nil || held.Status != "turned_back" || c.asked != 2 {
		t.Errorf("held %+v, asked %d", held, c.asked)
	}
}
