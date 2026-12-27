package githooks

import "strings"

// The events the Factory places a hook for.
const (
	preCommit    = "pre-commit"
	commitMsg    = "commit-msg"
	prePush      = "pre-push"
	postCheckout = "post-checkout"
	postMerge    = "post-merge"
)

var events = []string{preCommit, commitMsg, prePush, postCheckout, postMerge}

// after says whether git has already done its work when it runs the event's hook: such a hook never fails.
func after(event string) bool { return event == postCheckout || event == postMerge }

// marker is how a hook file says it is the Factory's: `on` replaces such a file and no other.
const marker = "# fomo-hooks: placed by `fomo hooks on`; do not edit."

// The hook finds the main checkout from its own place (<main>/.git/hooks), so every worktree runs the same launcher.
// Git's sh on Windows takes `fomo` for `fomo.exe`; the second name covers a sh that does not.
const hookHead = `#!/bin/sh
` + marker + `
unset CDPATH
main=$(cd "$(dirname "$0")/../.." && pwd)
fomo="$main/.fomo-bin/fomo"
[ -x "$fomo" ] || fomo="$fomo.exe"
`

// A commit or a push fails closed. `hooks run` exits 0 or 1 and has said why; any other status means it never ran.
const hookBefore = `if [ ! -x "$fomo" ]; then
    echo "EVENT: refused: no launcher at $main/.fomo-bin/fomo; run the first-download line in $main" >&2
    exit 1
fi
"$fomo" hooks run EVENT "$@"
status=$?
[ "$status" -le 1 ] && exit "$status"
echo "EVENT: refused: the hooks could not run (exit $status); in $main run .fomo-bin/fomo fomo-agents install, or move the pin back with .fomo-bin/fomo pin <last good suite>" >&2
exit 1
`

const hookAfter = `if [ ! -x "$fomo" ]; then
    echo "EVENT: warning: no launcher at $main/.fomo-bin/fomo, so nothing is placed; run the first-download line in $main" >&2
    exit 0
fi
"$fomo" hooks run EVENT "$@" || echo "EVENT: warning: the hooks could not run, so nothing is placed; in $main run .fomo-bin/fomo fomo-agents install" >&2
exit 0
`

func hookScript(event string) string {
	body := hookBefore
	if after(event) {
		body = hookAfter
	}
	return hookHead + strings.ReplaceAll(body, "EVENT", event)
}
