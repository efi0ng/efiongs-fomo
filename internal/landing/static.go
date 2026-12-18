package landing

import (
	"context"
	"regexp"
	"strings"
)

// StatusContext is the commit status the landing posts; only the landing bot's are trusted.
const StatusContext = "landing/tests"

var passed = regexp.MustCompile(`^(?:Tests passed|No checks needed) on ([0-9a-f]{40})$`)

// IsStaticOnly says whether a pull request's head can reuse its first parent's tests and run only the static checks:
// the head is a merge of exactly (parent, base); the parent has a trusted success whose base is older than this
// one, reached from it, with only prose changed between them; and the merge of the parent and this base is clean
// and is the head's own tree. Any doubt, and any failure to find out, is false.
func (e Env) IsStaticOnly(ctx context.Context, work, head, base string) bool {
	if len(e.Settings.ProseOnly) == 0 || e.Statuses == nil {
		return false
	}
	code, text := e.git(ctx, work, "show", "-s", "--format=%P", head)
	parents := strings.Fields(text)
	if code != 0 || len(parents) != 2 || parents[1] != base || !sha.MatchString(parents[0]) {
		return false
	}
	rows, err := e.Statuses(ctx, parents[0])
	if err != nil {
		return false
	}
	prior := ""
	for _, row := range rows { // newest first: only the landing bot's newest answer counts
		if row.Context == StatusContext && row.Creator == e.Settings.BotLogin {
			if row.State == "success" {
				if m := passed.FindStringSubmatch(row.Description); m != nil {
					prior = m[1]
				}
			}
			break
		}
	}
	if prior == "" || prior == base {
		return false
	}
	if code, _ := e.git(ctx, work, "merge-base", "--is-ancestor", prior, base); code != 0 {
		return false
	}
	code, text = e.git(ctx, work, "diff", "--name-only", "-z", "--no-renames", prior+"..."+base)
	if code != 0 || text == "" {
		return false
	}
	if !e.proseOnly(ctx, text) {
		return false
	}
	tree, conflicts, err := e.MergeTree(ctx, work, parents[0], base)
	_, want := e.git(ctx, work, "rev-parse", head+"^{tree}")
	return err == nil && len(conflicts) == 0 && tree != "" && tree == want
}

// proseOnly asks the project's command, with the paths (NUL-separated, as git wrote them) on stdin.
func (e Env) proseOnly(ctx context.Context, paths string) bool {
	done := e.Run(ctx, Command{Argv: e.Settings.ProseOnly, Dir: e.Release, Env: e.Environ, Stdin: paths, Timeout: seconds(e.Settings.Limits.Command)})
	return done.Err == nil && done.Code == 0
}
