package githooks

import (
	"io"
	"path/filepath"
	"slices"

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
}

// IsEvent says whether the Factory places a hook for event.
func IsEvent(event string) bool { return slices.Contains(events, event) }

// Run is the hook of event, with git's own arguments, in the folder git ran it in. The status is 1 when it refuses the
// commit or the push; the hooks git runs after its work is done always give 0.
func Run(event string, args []string, dir string, m Machine) int {
	out := newEventWriter(m.Out, event)
	defer out.flush()
	if after(event) {
		// post-checkout's third argument is 1 for a branch checkout, 0 for a file checkout.
		if event == postCheckout && (len(args) < 3 || args[2] != "1") {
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
	c, err := locate(dir)
	if err != nil {
		out.say("refused: %v", err)
		return false
	}
	t, err := loadTable(c.main)
	if err != nil {
		out.say("refused: %v (or turn the hooks off: remove them from %s)", err, c.hooksDir())
		return false
	}
	values := map[string]string{"main": c.main, "worktree": c.worktree}
	switch event {
	case preCommit:
		return steps(c, t.PreCommit, values, out)
	case commitMsg:
		if len(args) == 0 {
			out.say("refused: git named no message file; run the hook through git")
			return false
		}
		// git names the file relative to the worktree in a main checkout.
		message := filepath.FromSlash(args[0])
		if !filepath.IsAbs(message) {
			message = filepath.Join(c.worktree, message)
		}
		values["message"] = message
		return steps(c, t.CommitMsg, values, out)
	}
	refs, err := pushedRefs(c, m.In)
	if err != nil {
		out.say("refused: %v; run the push through git", err)
		return false
	}
	passed := true
	for _, ref := range refs {
		values["branch"], values["commit"] = ref.branch, ref.commit
		passed = steps(c, t.PrePush, values, out) && passed
	}
	return passed
}
