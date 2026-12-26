package planworktree

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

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
// It writes nothing when the checkout is clean, and one line when nothing can be checked. When only the history
// comparison fails (for example no fetched origin/<base>), the other findings are still reported, with one line
// saying so. It never fails the caller and changes nothing in the checkout: every git call skips optional locks and
// runs no fsmonitor hook or untracked cache, so neither the index nor any cache is rewritten.
func WarnMainCheckout(w io.Writer, main, base string) {
	found, unavailable, err := inspectMain(main, base)
	if err == nil && len(found) == 0 && unavailable != nil {
		err = unavailable
	}
	if err != nil {
		fmt.Fprintf(w, "warning: the main checkout could not be checked: %v\n", err)
		return
	}
	if unavailable != nil {
		found = append(found, fmt.Sprintf("(commits not on origin/%s could not be checked: %v)", base, unavailable))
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

// inspectMain is one line per finding. unavailable is the failure of the history comparison alone; err is any other
// failure, after which nothing is reported.
func inspectMain(main, base string) (found []string, unavailable, err error) {
	status, err := mainGit(main, "status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return nil, nil, err
	}
	changed, untracked := splitStatus(status)
	nested, err := nestedWorktrees(main)
	if err != nil {
		return nil, nil, err
	}
	untracked = slices.DeleteFunc(untracked, func(p string) bool { return insideAny(p, nested) })
	paths := append(append([]string{}, changed...), untracked...)
	if len(paths) > 0 {
		shown := paths[:min(len(paths), maxPaths)]
		for i, p := range shown {
			shown[i] = displayPath(p)
		}
		line := fmt.Sprintf("%d changed or untracked files: %s", len(paths), strings.Join(shown, ", "))
		if more := len(paths) - len(shown); more > 0 {
			line += fmt.Sprintf(" and %d more", more)
		}
		found = append(found, line)
	}
	// Full ref names: a tag named like the base or its remote-tracking ref must not stand in for it.
	if ahead, aerr := mainGit(main, "rev-list", "--count", "refs/remotes/origin/"+base+"..HEAD"); aerr != nil {
		unavailable = aerr
	} else if n, _ := strconv.Atoi(strings.TrimSpace(ahead)); n > 0 {
		found = append(found, fmt.Sprintf("%d commit(s) not on origin/%s", n, base))
	}
	head, err := mainGit(main, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, nil, err
	}
	switch head = strings.TrimSpace(head); {
	case head == "HEAD":
		found = append(found, "a detached head, not "+base)
	case head != "refs/heads/"+base:
		found = append(found, fmt.Sprintf("branch %s checked out, not %s", displayPath(strings.TrimPrefix(head, "refs/heads/")), base))
	}
	return found, unavailable, nil
}

// splitStatus reads `status --porcelain -z`: "XY path" entries, a rename or copy followed by its source path, which
// is changed too.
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
		if strings.ContainsAny(e[:2], "RC") && i+1 < len(entries) {
			i++
			changed = append(changed, entries[i])
		}
	}
	return changed, untracked
}

// nestedWorktrees is the roots, relative to main, of the linked worktrees registered inside it: a plan's own
// worktree there is not a stray write.
func nestedWorktrees(main string) ([]string, error) {
	out, err := mainGit(main, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, field := range strings.Split(out, "\x00") {
		root, ok := strings.CutPrefix(field, "worktree ")
		if !ok {
			continue
		}
		if rel, err := filepath.Rel(main, root); err == nil && rel != "." && filepath.IsLocal(rel) {
			roots = append(roots, filepath.ToSlash(rel))
		}
	}
	return roots, nil
}

func insideAny(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return path == r || strings.HasPrefix(path, r+"/") })
}

// displayPath quotes a path with a control character (a newline would start a fake line of the warning).
func displayPath(p string) string {
	if strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return strconv.Quote(p)
	}
	return p
}

// mainGit runs git in the main checkout without optional locks, fsmonitor or untracked cache, so the check never
// writes there and runs no configured hook.
func mainGit(main string, args ...string) (string, error) {
	pre := []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-C", main}
	out, err := command.New("git", append(pre, args...)...).Output()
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
