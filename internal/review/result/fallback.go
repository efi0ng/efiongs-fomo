package result

import (
	"fmt"
	"regexp"
)

// A review's settings may let a run go on with the pod's OpenCode when the wanted one cannot be installed: their report
// command then prints this line first, so it is the result's harness_version.
var keptLine = regexp.MustCompile(`^opencode ([0-9][0-9A-Za-z.+-]*) kept: opencode ([0-9][0-9A-Za-z.+-]*) could not be installed`)

// FallbackNote says in the tool's own fixed words that the run used another OpenCode than the wanted one; "" when it did
// not. The reason stays in harness_version and the record: it quotes npm, and a comment may be public.
func (r Result) FallbackNote() string {
	m := keptLine.FindStringSubmatch(r.HarnessVersion)
	if m == nil {
		return ""
	}
	return fmt.Sprintf("OpenCode %s ran, not the pinned %s, which could not be installed (the reason is in the record)", m[1], m[2])
}
