package githooks

import (
	"io"
	"path/filepath"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/githooks/scan"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// Machine is what a hook takes from the machine it runs on, so a test can give its own.
type Machine struct {
	In           io.Reader // git's standard input: the refs of a push
	Out          io.Writer
	Releases     launcher.Source
	Getenv       func(string) string
	Home         func() (string, error)
	GOOS, GOARCH string
	LookPath     func(string) (string, error) // finds a program on the path
}

// IsEvent says whether the Factory places a hook for event.
func IsEvent(event string) bool { return slices.Contains(repo.Events, event) }

// Run is the hook of event, with git's own arguments, in the folder git ran it in. The status is 1 when it refuses the
// commit or the push; the hooks git runs after its work is done always give 0.
func Run(event string, args []string, dir string, m Machine) int {
	out := newEventWriter(m.Out, event)
	defer out.flush()
	if after(event) {
		// post-checkout's third argument is 1 for a branch checkout, 0 for a file checkout.
		if event == repo.PostCheckout && (len(args) < 3 || args[2] != "1") {
			return 0
		}
		place(dir, m, out)
		return 0
	}
	if !check(event, args, dir, m, out) {
		return 1
	}
	return 0
}

// check runs every part of a commit or push event and says whether all passed. It fails closed: what it cannot read is
// a refusal.
func check(event string, args []string, dir string, m Machine, out *eventWriter) bool {
	c, err := repo.Locate(dir)
	if err != nil {
		out.say("refused: %v", err)
		return false
	}
	t, err := loadTable(c.Main)
	if err != nil {
		out.say("refused: %v (or turn the hooks off: remove them from %s)", err, c.HooksDir())
		return false
	}
	values := map[string]string{"main": c.Main, "worktree": c.Worktree}
	// The Factory's scans come first; every part reports before the refusal.
	scanner := scan.Scanner{Dir: c.Worktree, PrivateTerms: t.PrivateTerms, NoreplyIdentity: t.NoreplyIdentity, LookPath: m.LookPath, Say: out.say}
	switch event {
	case repo.PreCommit:
		passed := scanner.Commit()
		return steps(c, t.PreCommit, values, out) && passed
	case repo.CommitMsg:
		if len(args) == 0 {
			out.say("refused: git named no message file; run the hook through git")
			return false
		}
		// git names the file relative to the worktree in a main checkout.
		message := filepath.FromSlash(args[0])
		if !filepath.IsAbs(message) {
			message = filepath.Join(c.Worktree, message)
		}
		values["message"] = message
		passed := scanner.Message(message)
		return steps(c, t.CommitMsg, values, out) && passed
	}
	return checkPush(c, t, scanner, values, m.In, out)
}

// checkPush scans what the push brings and runs the project's steps for each ref. A push that brings no new commit has
// no scan and no step; an annotated tag it carries is still read, since its message is published too.
func checkPush(c repo.Clone, t table, scanner scan.Scanner, values map[string]string, in io.Reader, out *eventWriter) bool {
	refs, err := pushedRefs(c, in)
	if err != nil {
		out.say("refused: %v", err)
		return false
	}
	var tips, tags []string
	for _, ref := range refs {
		if !slices.Contains(tips, ref.commit) {
			tips = append(tips, ref.commit)
		}
		if ref.tag != "" {
			tags = append(tags, ref.tag)
		}
	}
	commits, err := scanner.NewCommits(tips)
	if err != nil {
		out.say("refused: cannot tell which commits are new: %v", err)
		return false
	}
	passed := scanner.Push(tips, commits, tags)
	if len(commits) == 0 {
		return passed
	}
	for _, ref := range refs {
		values["branch"], values["commit"] = ref.branch, ref.commit
		passed = steps(c, t.PrePush, values, out) && passed
	}
	return passed
}
