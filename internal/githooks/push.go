package githooks

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
)

// pushedRef is one ref a push creates or moves.
type pushedRef struct {
	branch string // the branch's name; any other ref in full
	commit string
	tag    string // the annotated tag's own id, when the ref is one
}

// pushedRefs reads what git gives a pre-push hook, one `<local ref> <local id> <remote ref> <remote id>` line for each
// ref. A ref the push deletes (no local id) brings nothing to check.
func pushedRefs(c repo.Clone, in io.Reader) ([]pushedRef, error) {
	var refs []pushedRef
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 4 {
			return nil, fmt.Errorf("cannot read the pushed ref %q; run the push through git", lines.Text())
		}
		id := fields[1]
		if strings.Trim(id, "0") == "" {
			continue
		}
		// An annotated tag's id is the tag's own. A ref to a file or a folder holds content no scan here reads.
		out, err := repo.Git(c.Worktree, "rev-parse", "--verify", "--quiet", id+"^{commit}")
		if err != nil {
			return nil, fmt.Errorf("%s names no commit, so it cannot be scanned", fields[2])
		}
		ref := pushedRef{branch: strings.TrimPrefix(fields[2], "refs/heads/"), commit: strings.TrimSpace(out)}
		if ref.commit != id {
			ref.tag = id
		}
		refs = append(refs, ref)
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("cannot read the pushed refs: %w", err)
	}
	return refs, nil
}
