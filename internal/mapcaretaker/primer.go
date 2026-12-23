package mapcaretaker

import (
	"fmt"
	"strings"
)

// DroppedPattern is the optional third argument of the job: the number of a dropped caretaker pull request.
const DroppedPattern = `\d+`

// Dropped is what a rerun takes from a closed caretaker pull request: its number, the diff of its first commit and its description.
type Dropped struct {
	PR       int
	Diff     string // the card's diff, and a split's new cards and the index line
	Findings string // the pull request's description: the report lines prtext.go writes
}

// primerLimit is how much of the diff and of the findings a primer keeps, so one large pull request cannot crowd out the prompt.
const primerLimit = 20000

// OwnPull says whether a pull request is the caretaker's for card: opened by the caretaker App, on the project's branch prefix, with the
// card as the one its description's Cards section names. why is empty when it is.
func OwnPull(s Settings, card, author, app, branch, body string) (why string) {
	switch {
	case app == "" || author != app:
		return fmt.Sprintf("it was opened by %q, not by the caretaker App", author)
	case s.BranchPrefix == "" || !strings.HasPrefix(branch, s.BranchPrefix):
		return fmt.Sprintf("its branch %q does not start with the caretaker's prefix", branch)
	case !strings.Contains(body, "## Cards\n\n- `"+s.CardPath(card)+"`:"):
		return "its description does not name " + s.CardPath(card) + " as its card"
	}
	return ""
}

// Primer is the starting point the first pass is given: each earlier edit and finding is kept only if it still holds at the new master.
func (d Dropped) Primer() string {
	return fmt.Sprintf("## Starting point: pull request #%d, dropped for a conflict\n\n"+
		"An earlier pass over this card was dropped because its update from the new master conflicted. Its edits and findings are below as a "+
		"starting point only. Keep an edit or a finding only if it still holds against the card as it is now in your clone; review the rest of the card as usual, "+
		"and run the acceptance check on what you finally report.\n\n### Its edits (diff of its first commit)\n\n```diff\n%s\n```\n\n### Its findings (its description)\n\n%s\n\n",
		d.PR, strings.TrimSpace(clip(d.Diff, primerLimit)), strings.TrimSpace(clip(d.Findings, primerLimit)))
}
