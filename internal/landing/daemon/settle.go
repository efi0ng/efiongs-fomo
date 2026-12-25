package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// SettlingName is the folder, under the job folder, that keeps a release's refusal until its comment is posted.
const SettlingName = "settling"

// unsettled says a merge of this repository's plan branch has no landed comment of the landing bot yet.
func (l *Loop) unsettled(pr githubapp.Pull, comments []githubapp.Comment) bool {
	if _, ok := queue.PlanSlug(pr.Head.Ref); !ok || pr.Head.Repo.FullName != l.Repo {
		return false
	}
	for _, c := range comments {
		if outcome, _ := queue.ResultOutcome(c.Body); c.Login == l.Facts.Markers.LandingBot && outcome == "landed" {
			return false
		}
	}
	return true
}

// settle releases and cleans up the merges GitHub made, including while the daemon was away. They come newest first, and
// the release of a newer merge covers the older ones it holds. A failed read stops the pass, so an older merge is never
// released before a newer one. It says whether a release was made and whether it met a merge it had not settled: the
// target moved, so the project's copy of the daemon is to be looked at.
func (l *Loop) settle(ctx context.Context, merged []githubapp.Pull) (released, settled bool) {
	for _, pr := range merged {
		made, met, err := l.settleOne(ctx, pr)
		settled = settled || met
		if err != nil {
			l.Say(fmt.Sprintf("PR #%d could not be settled: %v", pr.Number, err))
			break
		}
		released = made || released
	}
	return released, settled
}

func (l *Loop) receipt(commit string) string {
	return filepath.Join(l.Dir, SettlingName, commit+".json")
}

// releaseOnce asks for the release of the commit, or reads the refusal an earlier pass kept: a tag survives a lost
// comment on its own, but a refusal is kept until the comment is posted, too.
func (l *Loop) releaseOnce(ctx context.Context, commit, receipt string) (*queue.ReleaseEntry, error) {
	if data, err := os.ReadFile(receipt); err == nil {
		var kept queue.ReleaseEntry
		return &kept, json.Unmarshal(data, &kept)
	}
	if l.Hooks.Release == nil {
		return nil, nil
	}
	entry, err := l.Hooks.Release(ctx, commit)
	if err != nil && entry != nil && entry.Tag != "" {
		l.Say(fmt.Sprintf("release error after %s was made: %v", entry.Tag, err)) // the tag stands: it is on GitHub
	} else if err != nil {
		entry = &queue.ReleaseEntry{Error: err.Error()}
	}
	if entry != nil && entry.Error != "" {
		if err := keep(receipt, entry); err != nil {
			return entry, err
		}
	}
	return entry, nil
}

func keep(path string, entry *queue.ReleaseEntry) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (l *Loop) settleOne(ctx context.Context, pr githubapp.Pull) (released, met bool, err error) {
	commit := pr.MergeCommitSHA
	if !pr.Merged() || !sha40.MatchString(commit) {
		return false, false, nil
	}
	receipt := l.receipt(commit)
	comments, err := l.gh.ListComments(ctx, pr.Number)
	if err != nil {
		return false, false, err
	}
	if !l.unsettled(pr, comments) {
		return false, false, dropReceipt(receipt)
	}
	entry, err := l.releaseOnce(ctx, commit, receipt)
	released = entry != nil && entry.Tag != ""
	if err != nil {
		return released, true, err
	}
	if l.Landed != nil {
		if line := l.Landed(ctx, pr); line != "" {
			l.Say(line)
		}
	}
	result := queue.Result{Outcome: "landed", Commit: &commit, Target: pr.Base.Ref, Release: entry, ApprovedHead: &pr.Head.SHA}
	prior := queue.Prior{Unread: true}
	if comments, err := l.gh.ListComments(ctx, pr.Number); err != nil {
		l.Say(fmt.Sprintf("PR #%d: its comments could not be read for the total cost: %v", pr.Number, err))
	} else {
		prior = queue.Prior{Comments: comments}
	}
	if err := l.gh.PostComment(ctx, pr.Number, queue.ResultComment(result, prior, l.Facts.Markers, l.Facts.Target)); err != nil {
		return released, true, err
	}
	return released, true, dropReceipt(receipt)
}

func dropReceipt(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
