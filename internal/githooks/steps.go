package githooks

import (
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
)

// steps runs the project's commands of an event in order, in the worktree, with git's variables as git set them (a
// commit of some files has its own index). Every step runs, so each reports before the refusal.
func steps(c repo.Clone, list []step, values map[string]string, out *eventWriter) bool {
	passed := true
	for _, s := range list {
		argv, err := expand(s, values)
		if err == nil {
			err = out.program(c.Worktree, nil, argv)
		} else {
			argv = s.Run
		}
		if err != nil {
			out.say("refused: `%s` failed: %v; fix what it reports, or change its run in factory.toml of %s", strings.Join(argv, " "), err, c.Main)
			passed = false
		}
	}
	return passed
}
