package planworktree

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// MainCheckout is the main checkout of the repository that holds dir: the parent of the shared git folder, so a run
// from one of its worktrees finds it too.
func MainCheckout(dir string) (string, error) {
	out, err := command.New("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", fmt.Errorf("%s is not in a git repository", dir)
	}
	common := strings.TrimSpace(string(out))
	if filepath.Base(common) != ".git" {
		return "", fmt.Errorf("%s: the repository has no main checkout (a bare repository)", common)
	}
	return filepath.Dir(common), nil
}

// maxPaths is how many paths the warning names before it says "and N more".
const maxPaths = 10

// WarnMainCheckout writes one block to w when the main checkout holds what no plan should leave there: changed or
// untracked files, commits not on origin/<base> (as last fetched), or another branch than base (or a detached head).
// It writes nothing when the checkout is clean, and one line when it cannot be checked. It never fails the caller and
// changes nothing in the checkout: every git call skips optional locks, so the index is not rewritten.
func WarnMainCheckout(w io.Writer, main, base string) {
	found, err := inspectMain(main, base)
	if err != nil {
		fmt.Fprintf(w, "warning: the main checkout could not be checked: %v\n", err)
		return
	}
	if len(found) == 0 {
		return
	}
	fmt.Fprintf(w, "warning: the main checkout %s has\n", main)
	for _, line := range found {
		fmt.Fprintf(w, "  %s\n", line)
	}
	fmt.Fprintln(w, "Move to your worktree, and restore here, only files this session or the agents it ran wrote (check their reports).")
	fmt.Fprintln(w, "Leave the rest and name them in your report: they may be the owner's or another session's.")
}

// inspectMain is one line per finding.
func inspectMain(main, base string) ([]string, error) {
	status, err := mainGit(main, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	changed, untracked := splitStatus(status)
	var found []string
	paths := append(append([]string{}, changed...), untracked...)
	if len(paths) > 0 {
		shown := paths[:min(len(paths), maxPaths)]
		line := fmt.Sprintf("%d changed or untracked files: %s", len(paths), strings.Join(shown, ", "))
		if more := len(paths) - len(shown); more > 0 {
			line += fmt.Sprintf(" and %d more", more)
		}
		found = append(found, line)
	}
	ahead, err := mainGit(main, "rev-list", "--count", "origin/"+base+"..HEAD")
	if err != nil {
		return nil, err
	}
	if n, _ := strconv.Atoi(strings.TrimSpace(ahead)); n > 0 {
		found = append(found, fmt.Sprintf("%d commit(s) not on origin/%s", n, base))
	}
	branch, err := mainGit(main, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil, err
	}
	switch branch = strings.TrimSpace(branch); {
	case branch == "HEAD":
		found = append(found, "a detached head, not "+base)
	case branch != base:
		found = append(found, fmt.Sprintf("branch %s checked out, not %s", branch, base))
	}
	return found, nil
}

// splitStatus reads `status --porcelain -z`: "XY path" entries, a rename or copy followed by its source path.
func splitStatus(out string) (changed, untracked []string) {
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		if e[:2] == "??" {
			untracked = append(untracked, e[3:])
			continue
		}
		changed = append(changed, e[3:])
		if strings.ContainsAny(e[:2], "RC") {
			i++
		}
	}
	return changed, untracked
}

// mainGit runs git in the main checkout without optional locks, so the check never writes there.
func mainGit(main string, args ...string) (string, error) {
	out, err := command.New("git", append([]string{"--no-optional-locks", "-C", main}, args...)...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			first, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
			return "", fmt.Errorf("git %s: %s", args[0], first)
		}
		return "", fmt.Errorf("git %s: %v", args[0], err)
	}
	return string(out), nil
}
