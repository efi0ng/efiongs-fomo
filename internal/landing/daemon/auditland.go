package daemon

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// A pull request of the daemon's own map caretaker lands with no approval, but only inside limits the daemon checks itself,
// from GitHub's facts and the audit's own record: nothing the pull request says of itself counts.

// Standing is how the audit's schedule stands for a branch.
type Standing int

const (
	NotRecorded     Standing = iota // no finished ok record of the schedule names this branch and pull request
	AuditRunning                    // a run of the schedule has not ended: its pull request is not recorded yet
	AuditRecordedOK                 // a finished ok record names this branch and pull request
)

// AuditRecord is what a finished ok record of the audit schedule says of the pull request it opened.
type AuditRecord struct {
	Head string // the commit the run pushed
	Card string // the audited card's file name
	Run  string // the run's id in the schedule's records
}

// AuditRecords is the audit schedule's records.
type AuditRecords interface {
	Recorded(ctx context.Context, now time.Time, branch string, number int) (AuditRecord, Standing, error)
}

// AuditReads is what the limits ask of GitHub.
type AuditReads interface {
	PullCommits(ctx context.Context, number int) ([]githubapp.Commit, error)
	PullFiles(ctx context.Context, number int) ([]githubapp.PullFile, error)
	OnBranch(ctx context.Context, sha, branch string) (bool, error)
}

// Merger merges a recorded audit's pull request with a merge commit, only while its head is still sha. The only caller is
// the loop's audit path.
type Merger interface {
	MergePull(ctx context.Context, number int, sha, title string) error
}

// ErrTreeConflict is the answer of AuditLanding.Tree for two commits whose merge conflicts.
var ErrTreeConflict = errors.New("the two conflict")

// AuditCheck is what the audit hook says of one pull request. Held says it waits (a run has not ended, or a read failed);
// Recorded says it is a recorded audit, and Broken the limit it breaks, "" for none.
type AuditCheck struct {
	Held     *Held
	Recorded bool
	Broken   string
	Record   AuditRecord // of a recorded one
}

// AuditLanding is the audit's limits. Make it with the fields set; Check is the loop's Hooks.Audit.
type AuditLanding struct {
	Records  AuditRecords
	GitHub   AuditReads
	Settings mapcaretaker.Settings
	Author   string // the login that opens audit pull requests
	Target   string
	// Tree is the tree of the daemon's own trial merge of second into first, for a pull request; ErrTreeConflict when the
	// two conflict, any other error when the trial could not be made. Nil where the daemon updates no audit's branch: then
	// any commit after the run's is outside the limits.
	Tree func(ctx context.Context, number int, first, second string) (string, error)
	Now  func() time.Time

	checked map[int]checked
}

type checked struct {
	head   string
	broken string
}

// Check is the loop's audit hook. A pull request whose branch is not the audit's is none of its business (the zero answer);
// one with the prefix and no finished record is left to the card-review rule, which turns it back as it does any other.
func (a *AuditLanding) Check(ctx context.Context, pr githubapp.Pull) (AuditCheck, error) {
	if !strings.HasPrefix(pr.Head.Ref, a.Settings.BranchPrefix) {
		return AuditCheck{}, nil
	}
	record, standing, err := a.Records.Recorded(ctx, a.Now(), pr.Head.Ref, pr.Number)
	switch {
	case err != nil:
		return AuditCheck{Held: &Held{Status: "deferred", Message: fmt.Sprintf("the audit's records could not be read: %v", err)}}, nil
	case standing == AuditRunning:
		return AuditCheck{Held: &Held{Status: "deferred", Message: "an audit run has not ended"}}, nil
	case standing == NotRecorded:
		return AuditCheck{}, nil
	}
	if done, ok := a.checked[pr.Number]; ok && done.head == pr.Head.SHA {
		return AuditCheck{Recorded: true, Broken: done.broken, Record: record}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*CallLimit)
	defer cancel()
	broken, err := a.limits(ctx, pr, record)
	if err != nil { // a read that failed says nothing of the limits: the pull request waits and is read again
		return AuditCheck{Held: &Held{Status: "deferred", Message: fmt.Sprintf("the audit's limits could not be read: %v", err)}}, nil
	}
	if a.checked == nil {
		a.checked = map[int]checked{}
	}
	a.checked[pr.Number] = checked{pr.Head.SHA, broken}
	return AuditCheck{Recorded: true, Broken: broken, Record: record}, nil
}

// Recognises is how a project that does not land audits by itself (`land` off) tells its own audit's pull request: a
// finished ok record of the schedule names its branch and number, the author is the audit's when one is set, and the
// files are nothing, the audited card, or that card with one new card and the index. Such a pull request may carry the
// audit's card lines but lands only by the owner's approval. Held says it waits (a run has not ended, or a read failed).
func (a *AuditLanding) Recognises(ctx context.Context, pr githubapp.Pull) (bool, *Held) {
	if !strings.HasPrefix(pr.Head.Ref, a.Settings.BranchPrefix) || a.Author != "" && pr.User.Login != a.Author {
		return false, nil
	}
	record, standing, err := a.Records.Recorded(ctx, a.Now(), pr.Head.Ref, pr.Number)
	switch {
	case err != nil:
		return false, &Held{Status: "deferred", Message: fmt.Sprintf("the audit's records could not be read: %v", err)}
	case standing == AuditRunning:
		return false, &Held{Status: "deferred", Message: "an audit run has not ended"}
	case standing == NotRecorded || record.Card == "" || a.Settings.IsProtected(record.Card):
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, CallLimit)
	defer cancel()
	files, err := a.GitHub.PullFiles(ctx, pr.Number)
	if err != nil {
		return false, &Held{Status: "deferred", Message: fmt.Sprintf("the audit's files could not be read: %v", err)}
	}
	return a.files(files, record.Card) == "", nil
}

// limits is the first limit the pull request breaks, "" for none; an error is a read that failed.
func (a *AuditLanding) limits(ctx context.Context, pr githubapp.Pull, record AuditRecord) (string, error) {
	switch {
	case pr.User.Login != a.Author:
		return fmt.Sprintf("its author is %s, not %s", pr.User.Login, a.Author), nil
	case record.Card == "" || a.Settings.IsProtected(record.Card):
		return fmt.Sprintf("the audited card %q is protected or unnamed", record.Card), nil
	}
	if broken, err := a.commits(ctx, pr, record); broken != "" || err != nil {
		return broken, err
	}
	files, err := a.GitHub.PullFiles(ctx, pr.Number)
	if err != nil {
		return "", err
	}
	return a.files(files, record.Card), nil
}

// commits checks the chain: the record's commit first, then only update merges, the last of them the head.
func (a *AuditLanding) commits(ctx context.Context, pr githubapp.Pull, record AuditRecord) (string, error) {
	commits, err := a.GitHub.PullCommits(ctx, pr.Number)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(commits, func(c githubapp.Commit) bool { return c.SHA == record.Head })
	if i < 0 {
		return fmt.Sprintf("its first commit is not the audit's recorded %.7s", record.Head), nil
	}
	if a.Tree == nil && (len(commits) != 1 || pr.Head.SHA != record.Head) {
		return fmt.Sprintf("it has commits after the audit's recorded %.7s, and nothing updates its branch here", record.Head), nil
	}
	previous, used := commits[i], 1
	for {
		var next []githubapp.Commit
		for _, c := range commits {
			if len(c.Parents) > 0 && c.Parents[0] == previous.SHA {
				next = append(next, c)
			}
		}
		if len(next) == 0 {
			break
		}
		if len(next) > 1 {
			return fmt.Sprintf("%d commits follow %.7s", len(next), previous.SHA), nil
		}
		broken, err := a.updateMerge(ctx, pr.Number, previous, next[0])
		if broken != "" || err != nil {
			return broken, err
		}
		previous, used = next[0], used+1
	}
	switch {
	case used != len(commits):
		return "it has a commit that is neither the audit's nor an update merge of it", nil
	case previous.SHA != pr.Head.SHA:
		return fmt.Sprintf("its head %.7s is not the end of the audit's commits", pr.Head.SHA), nil
	}
	return "", nil
}

// updateMerge says why c is not an update merge of previous: two parents, the first previous, the second on the target, and
// the tree of the daemon's own merge of the two.
func (a *AuditLanding) updateMerge(ctx context.Context, number int, previous, c githubapp.Commit) (string, error) {
	if len(c.Parents) != 2 {
		return fmt.Sprintf("commit %.7s after the audit's is not an update merge (it has %d parents)", c.SHA, len(c.Parents)), nil
	}
	second := c.Parents[1]
	onTarget, err := a.GitHub.OnBranch(ctx, second, a.Target)
	if err != nil {
		return "", err
	}
	if !onTarget {
		return fmt.Sprintf("commit %.7s merges %.7s, which is not on %s", c.SHA, second, a.Target), nil
	}
	tree, err := a.Tree(ctx, number, previous.SHA, second)
	if err != nil && !errors.Is(err, ErrTreeConflict) {
		return "", err // a fetch or Git failure says nothing of the commit: the pull request waits and is read again
	}
	if err != nil {
		return fmt.Sprintf("commit %.7s is not the merge of %.7s and %.7s the daemon makes: %v", c.SHA, previous.SHA, second, err), nil
	}
	if tree != c.Tree {
		return fmt.Sprintf("commit %.7s has a tree the daemon's own merge of %.7s and %.7s does not give", c.SHA, previous.SHA, second), nil
	}
	return "", nil
}

// files says why the diff is more than an audit may change, "" when it is nothing, the audited card, or that card with one
// new card and the index (a split). A protected card stops it whatever else holds.
func (a *AuditLanding) files(files []githubapp.PullFile, card string) string {
	s := a.Settings
	var hasCard, hasIndex bool
	var added []string
	for _, f := range files {
		for _, name := range []string{f.Name, f.Previous} {
			if name != "" && path.Dir(name) == s.CardDir && s.IsProtected(path.Base(name)) {
				return fmt.Sprintf("it changes the protected card %s", name)
			}
		}
		switch {
		case f.Name == s.CardPath(card) && f.Status == "modified":
			hasCard = true
		case f.Name == s.IndexPath() && f.Status == "modified":
			hasIndex = true
		case f.Status == "added" && path.Dir(f.Name) == s.CardDir && strings.HasSuffix(f.Name, ".md"):
			added = append(added, f.Name)
		default:
			return fmt.Sprintf("it changes %s (%s), which an audit may not", f.Name, f.Status)
		}
	}
	if len(added) == 0 && !hasIndex || len(added) == 1 && hasIndex && hasCard {
		return ""
	}
	return "its changes are not the card alone, or the card with one new card and the index"
}
