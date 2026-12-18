package landing

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// committer is the identity of the throwaway merge: it is read by nobody and lands nowhere.
var committer = []string{"-c", "user.name=landing-scope", "-c", "user.email=landing-scope@localhost.invalid"}

// Merged is the trial merge of a head into a base, and what the diff needs.
type Merged struct {
	Merge       string // the merge commit, in the clone's object store
	StartScript string
	Scope       Scope
	Changed     []string
}

// MergeTree is the tree of merging head into base and the files that conflict (none when it merges cleanly). It
// changes no ref, index or file. An error means git could not say.
func (e Env) MergeTree(ctx context.Context, work, base, head string) (tree string, conflicts []string, err error) {
	code, text := e.git(ctx, work, "-c", "merge.conflictStyle=merge", "merge-tree", "--write-tree", "--name-only", base, head)
	lines := strings.Split(text, "\n")
	if code == 0 {
		return lines[0], nil, nil
	}
	if code == 1 {
		for _, line := range lines[1:] {
			if line == "" {
				break
			}
			conflicts = append(conflicts, line)
		}
		if len(conflicts) > 0 {
			return lines[0], conflicts, nil
		}
	}
	return "", nil, fmt.Errorf("git merge-tree exited %d: %s", code, text)
}

// WorkOutScope builds the trial merge of head into base in a temporary worktree of work (the clone keeps its HEAD,
// index and files), reads the start script from it and works out the scope with the merged commit's own code. Anything
// that goes wrong is a `full` scope with the reason; the start script then comes from the base, and from the
// installed release when that cannot be read either.
func (e Env) WorkOutScope(ctx context.Context, work, branch, base, head string) Merged {
	m, err := e.mergeAndScope(ctx, work, branch, base, head)
	if err != nil {
		m.Scope = Scope{Key: Full, Uncovered: FailedWords + ": " + err.Error(), Static: true}
	}
	if m.StartScript == "" {
		if m.StartScript = e.readScript(ctx, work, base); m.StartScript == "" {
			m.StartScript = e.releaseScript()
		}
	}
	return m
}

func (e Env) mergeAndScope(ctx context.Context, work, branch, base, head string) (m Merged, err error) {
	// The separate user only passes through the holder to the tree (mode 0711); the tree is the job's own.
	holder, err := os.MkdirTemp("", "landing-scope-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(holder)
	if err := os.Chmod(holder, 0o711); err != nil {
		return m, err
	}
	tree := filepath.Join(holder, "tree")
	if code, text := e.git(ctx, work, "worktree", "add", "--detach", "-q", tree, base); code != 0 {
		return m, scopeFailed("could not make a worktree: " + text)
	}
	defer func() {
		e.git(context.WithoutCancel(ctx), work, "worktree", "remove", "--force", tree)
		e.git(context.WithoutCancel(ctx), work, "worktree", "prune")
	}()
	if code, text := e.git(ctx, tree, append(committer, "merge", "-q", "-m", "scope merge", head)...); code != 0 {
		e.git(ctx, tree, "merge", "--abort")
		return m, scopeFailed(fmt.Sprintf("%s does not merge into %s: %s", head, base[:7], text))
	}
	code, merge := e.git(ctx, tree, "rev-parse", "HEAD")
	if code != 0 {
		return m, scopeFailed("could not read the merge")
	}
	m.Merge = merge
	m.StartScript = e.readScript(ctx, tree, merge) // before the scope code, which may fail: the merge itself was built
	revisions := base + "..." + merge
	code, text := e.git(ctx, tree, "diff", "--name-only", "-z", "--no-renames", revisions)
	if code != 0 {
		return m, scopeFailed("could not read the diff: " + text)
	}
	for _, path := range strings.Split(text, "\x00") {
		if path != "" {
			m.Changed = append(m.Changed, path)
		}
	}
	cards, err := e.cardsOnly(ctx, tree, revisions, branch, m.Changed)
	if err != nil {
		return m, err
	}
	if cards {
		m.Scope = Scope{Key: None, Note: CardsOnly}
		return m, nil
	}
	scope, err := e.RunScopeCode(ctx, tree, base, merge)
	if err != nil {
		return m, err
	}
	m.Scope = e.withFloor(covered(scope), m.Changed)
	return m, nil
}
