// Package passes is a project's record of the trees whose whole suite passed, which a release line that needs a full
// pass reads (release.Line.FullPass). The central daemon writes it, from the record of a run it has accepted and a tree
// it worked out in its own clone, so what a product box says of the tree it tested is never taken on its word. No job
// token reaches it: a box writes under runs/ and scheduled/ alone.
//
// passes/<tree>/full.json says the whole suite passed on the tree. passes/<tree>/docs.json says the tree differs from
// the commit it names only by what the project's scope command calls nothing to test, or from the tree it names only by
// the prose that came into the target before a retest of the static checks alone. Both are read by name, so the search
// never lists the store.
package passes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// MaxDocsSteps is how many documentation-only changes in a row are followed back to a full pass: a search reads at most
// two objects for each, and one more.
const MaxDocsSteps = 50

const (
	folder   = "passes"
	fullName = "full.json"
	docsName = "docs.json"
)

// Store is the log store as far as passes are read and written: a landing.Cistore.
type Store interface {
	Get(ctx context.Context, key string) (text string, ok bool, err error)
	Put(ctx context.Context, key, text string) error
}

// Log is one project's passes: its place in the log store, and the daemon's own clone, which says what tree a commit has.
type Log struct {
	Git    landing.Git
	Work   string
	Target string
	Store  Store
	Prefix string
	// Ensure makes the clone when it is not there.
	Ensure func(ctx context.Context, work string) error
	// Statuses are a commit's, newest first, and Bot is the landing bot, whose alone count: what a retest's earlier test
	// passed on. nil notes nothing of a retest.
	Statuses func(ctx context.Context, sha string) ([]githubapp.Status, error)
	Bot      string
}

// entry is a marker: the run it rests on and, for a documentation-only change, the commit it was tested against or, for a
// retest, the merged tree of the earlier test, which no commit has.
type entry struct {
	RunID string `json:"run_id"`
	Base  string `json:"base,omitempty"`
	Tree  string `json:"tree,omitempty"`
}

// record is what a pass rests on, of a run's result document. A member that is missing or of another type, as an older
// release may have written it, is no pass.
type record struct {
	Outcome        string   `json:"outcome"`
	ExitStatus     *int     `json:"exit_status"`
	RunID          string   `json:"run_id"`
	BranchHead     string   `json:"branch_head"`
	Tree           string   `json:"tree"`
	Scope          string   `json:"scope"`
	ScopeNote      string   `json:"scope_note"`
	ScopeUncovered string   `json:"scope_uncovered"`
	ResultRead     bool     `json:"result_read"`
	FlakyAccepted  []string `json:"flaky_accepted"`
}

// errLacks is a commit git says it does not have.
var errLacks = errors.New("git has no such commit")

var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// passed reads a record that passed: its result was read and it accepted no failure as flaky.
func passed(data []byte) (record, bool) {
	var r record
	ok := json.Unmarshal(data, &r) == nil && (r.Outcome == "tested" || r.Outcome == "verified") &&
		r.ExitStatus != nil && *r.ExitStatus == 0 && r.ResultRead && r.RunID != "" &&
		r.FlakyAccepted != nil && len(r.FlakyAccepted) == 0
	return r, ok
}

// Test notes what the accepted record of a pull request's test shows of the tree of merging the request's head into its
// base. A record that shows nothing is no error.
func (l Log) Test(ctx context.Context, req landing.Request, data []byte) error {
	r, ok := passed(data)
	if !ok || r.Outcome != "tested" || (r.Scope != landing.Full && r.Scope != landing.None && r.Scope != landing.StaticOnly) {
		return nil
	}
	if err := l.fetch(ctx, req.Branch); err != nil {
		return err
	}
	code, text := l.git(ctx, "merge-tree", "--write-tree", req.Base, req.Head)
	if code != 0 {
		return fmt.Errorf("the tree of %s merged into %s cannot be worked out: %s", req.Head, req.Base, text)
	}
	tree, _, _ := strings.Cut(text, "\n")
	switch {
	case r.Tree != tree:
		return nil
	case r.Scope == landing.Full:
		return l.put(ctx, tree, fullName, entry{RunID: r.RunID})
	case r.ScopeUncovered != "" || r.ScopeNote == landing.CardsOnly: // only the scope command says "documentation only"
		return nil
	}
	note := entry{RunID: r.RunID, Base: req.Base}
	var before string
	var err error
	if r.Scope == landing.StaticOnly {
		before, err = l.retested(ctx, req)
		note = entry{RunID: r.RunID, Tree: before}
	} else {
		before, err = l.tree(ctx, req.Base)
	}
	if err != nil || before == "" || before == tree {
		return err
	}
	if note.Tree != "" {
		if found, err := l.find(ctx, before); err != nil || !found {
			return err
		}
	}
	// A marker that already leads to a pass stays: the new base may have none.
	if found, err := l.find(ctx, tree); err != nil || found {
		return err
	}
	return l.put(ctx, tree, docsName, note)
}

// retested is the merged tree that a retest's earlier test ran on, "" when the head is not that test's head with the
// target merged in and nothing else. It repeats what landing.Env.IsStaticOnly asks of GitHub and git, so the product box
// is believed only of its own run: that the target changed in prose alone, and that the static checks passed.
func (l Log) retested(ctx context.Context, req landing.Request) (string, error) {
	if l.Statuses == nil {
		return "", nil
	}
	code, text := l.git(ctx, "show", "-s", "--format=%P", req.Head)
	if code != 0 {
		return "", fmt.Errorf("the parents of %s cannot be read: %s", req.Head, text)
	}
	parents := strings.Fields(text)
	if len(parents) != 2 || parents[1] != req.Base {
		return "", nil
	}
	rows, err := l.Statuses(ctx, parents[0])
	if err != nil {
		return "", fmt.Errorf("the statuses of %s cannot be read: %w", parents[0], err)
	}
	base, ok := landing.TestedBase(rows, l.Bot)
	if !ok {
		return "", nil
	}
	if on, err := landing.IsAncestor(ctx, l.Git, l.Work, base, req.Base); err != nil || !on {
		return "", err
	}
	head, err := l.tree(ctx, req.Head)
	if err != nil {
		return "", err
	}
	if code, text = l.git(ctx, "merge-tree", "--write-tree", parents[0], req.Base); code != 0 || text != head {
		return "", nil // a conflict settled by hand, or a change of the merge's own
	}
	if code, text = l.git(ctx, "merge-tree", "--write-tree", base, parents[0]); code != 0 {
		return "", fmt.Errorf("the tree of %s merged into %s cannot be worked out: %s", parents[0], base, text)
	}
	return text, nil
}

// Suite notes a whole-suite run that passed on a commit of the target.
func (l Log) Suite(ctx context.Context, data []byte) error {
	r, ok := passed(data)
	if !ok || r.Outcome != "verified" || r.Scope != landing.Full || !commitID.MatchString(r.BranchHead) {
		return nil
	}
	if err := l.fetch(ctx, l.Target); err != nil {
		return err
	}
	if on, err := l.OnTarget(ctx, r.BranchHead); err != nil || !on {
		return err
	}
	tree, err := l.tree(ctx, r.BranchHead)
	if err != nil || r.Tree != tree {
		return err
	}
	return l.put(ctx, tree, fullName, entry{RunID: r.RunID})
}

// Find says whether a full pass is on record for the commit, its own tree's or that of a tree it differs from only in
// documentation. The clone must hold the commit. An error says the answer is not known.
func (l Log) Find(ctx context.Context, commit string) (bool, error) {
	if l.Store == nil {
		return false, errors.New("the daemon file has no [logstore]")
	}
	tree, err := l.tree(ctx, commit)
	if err != nil {
		return false, err
	}
	return l.find(ctx, tree)
}

func (l Log) find(ctx context.Context, tree string) (bool, error) {
	for range MaxDocsSteps + 1 {
		if _, found, err := l.get(ctx, tree, fullName); err != nil || found {
			return found, err
		}
		docs, found, err := l.get(ctx, tree, docsName)
		if err == nil && found && commitID.MatchString(docs.Tree) {
			tree = docs.Tree
			continue
		}
		if err != nil || !found || !commitID.MatchString(docs.Base) {
			return false, err
		}
		if tree, err = l.tree(ctx, docs.Base); errors.Is(err, errLacks) {
			return false, nil // a marker on a commit git does not have leads nowhere
		} else if err != nil {
			return false, err
		}
	}
	return false, nil
}

// OnTarget says the commit is on the target as it was last fetched. An error says git could not tell.
func (l Log) OnTarget(ctx context.Context, commit string) (bool, error) {
	return landing.IsAncestor(ctx, l.Git, l.Work, commit, "origin/"+l.Target)
}

func (l Log) git(ctx context.Context, args ...string) (int, string) {
	return l.Git(ctx, l.Work, args...)
}

func (l Log) fetch(ctx context.Context, branch string) error {
	if err := l.Ensure(ctx, l.Work); err != nil {
		return err
	}
	for _, b := range []string{l.Target, branch} {
		if code, text := l.git(ctx, "fetch", "-q", "origin", "+refs/heads/"+b+":refs/remotes/origin/"+b); code != 0 {
			return fmt.Errorf("%s could not be fetched: %s", b, text)
		}
	}
	return nil
}

func (l Log) tree(ctx context.Context, commit string) (string, error) {
	code, text := l.git(ctx, "rev-parse", "--verify", "-q", commit+"^{tree}")
	if code == 1 { // git answered, and has no such commit: any other failure says nothing of it
		return "", fmt.Errorf("%w: %s in %s", errLacks, commit, l.Work)
	}
	if code != 0 || !commitID.MatchString(text) {
		return "", fmt.Errorf("the tree of %s cannot be read in %s", commit, l.Work)
	}
	return text, nil
}

func (l Log) key(tree, name string) string { return path.Join(l.Prefix, folder, tree, name) }

// get is the tree's marker; one that cannot be understood is none.
func (l Log) get(ctx context.Context, tree, name string) (entry, bool, error) {
	text, found, err := l.Store.Get(ctx, l.key(tree, name))
	var e entry
	if err != nil || !found || json.Unmarshal([]byte(text), &e) != nil || e.RunID == "" {
		return entry{}, false, err
	}
	return e, true, nil
}

func (l Log) put(ctx context.Context, tree, name string, e entry) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return l.Store.Put(ctx, l.key(tree, name), string(data))
}
