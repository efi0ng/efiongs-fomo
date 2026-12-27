package githooks

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// pushedRef is one ref a push creates or moves.
type pushedRef struct {
	branch string // the branch's name; any other ref in full
	commit string
}

// pushedRefs reads what git gives a pre-push hook, one `<local ref> <local id> <remote ref> <remote id>` line for each
// ref. A ref the push deletes (no local id) brings nothing to check.
func pushedRefs(c clone, in io.Reader) ([]pushedRef, error) {
	var refs []pushedRef
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 4 {
			return nil, fmt.Errorf("cannot read the pushed ref %q", lines.Text())
		}
		id := fields[1]
		if strings.Trim(id, "0") == "" {
			continue
		}
		// An annotated tag's id is the tag's own.
		if out, err := git(c.worktree, "rev-parse", "--verify", "--quiet", id+"^{commit}"); err == nil {
			id = strings.TrimSpace(out)
		}
		refs = append(refs, pushedRef{branch: strings.TrimPrefix(fields[2], "refs/heads/"), commit: id})
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("cannot read the pushed refs: %w", err)
	}
	return refs, nil
}
