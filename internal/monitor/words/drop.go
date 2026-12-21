package words

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Drop (owner 2026-12-10): a session's pod can be dropped at any time; any other pod only while a warning names it, and
// only the review and audit pods through the provider's own remove. A drop that finds unpushed work asks a second question, and
// only its yes runs `--force`: so `drop_force` is never offered without the second question in front of it, whether the report said
// "unpushed" (or nothing) at the first question, or the plain drop was refused.
const (
	dropKind      = "drop"       // .fomo-bin/fomo dev-pod drop --json NAME, which looks for unpushed work itself
	dropForceKind = "drop_force" // the same with --force: always behind the second question
	dropQuestion  = "Drop this pod?"
	keepIt        = "Keep it"
)

var sessionPodName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidPodName is a session's pod name in the shape that may go on a command line: lower-case words joined by hyphens.
func ValidPodName(name string) bool { return sessionPodName.MatchString(name) }

// Why a drop was refused, as `dev-pod drop --json` says in "refused".
const (
	refusedUnpushed   = "unpushed"
	refusedLookFailed = "look_failed"
	refusedNoAnswer   = "no_answer"
)

// refusalFor is why the newest command was this pod's plain drop and it ended refused, "" when it did not. It reads the drop's JSON
// (the last line that is one, for dev-pod prints its `dev-pod: <reason>` line on stderr after it): exit 1, this pod's name and a
// reason it knows. Exit 1 alone is any error; another pod's refusal, an older press's, a log with no readable JSON (a crash, exit 2
// or 3) and an unknown reason are not this, so `drop_force` never opens without the second question. A refusal older than this
// window is an earlier press's, so only a press here leads to the second question.
func refusalFor(in Inputs, name string) string {
	a := in.Activity
	if !a.OK() || a.V.Running || a.V.Age > in.WindowAge || a.V.Action != dropKind+":"+name || a.V.ExitCode == nil || *a.V.ExitCode != 1 {
		return ""
	}
	var result struct {
		Name    string `json:"name"`
		Refused string `json:"refused"`
	}
	if json.Unmarshal([]byte(a.V.LastJSON), &result) != nil || result.Name != name {
		return ""
	}
	switch result.Refused {
	case refusedUnpushed, refusedLookFailed, refusedNoAnswer:
		return result.Refused
	}
	return ""
}

func sureAsk(why string) *Ask {
	detail := "There's unpushed work on the pod. It will be lost."
	switch why {
	case refusedLookFailed:
		detail = "Couldn't look for unpushed work on the pod."
	case refusedNoAnswer:
		detail = "The pod didn't answer, so there's no telling if it has unpushed work."
	case "":
		detail = "Can't tell if there's unpushed work on the pod."
	}
	return &Ask{"Are you sure?", detail, "Drop anyway", keepIt}
}

// dropping is whether this pod's drop command runs now: its button is not offered until the command ends.
func dropping(in Inputs, name string) bool {
	running := in.running()
	return contains(running, dropKind+":"+name) || contains(running, dropForceKind+":"+name)
}

// wasDropped is whether the newest command was this pod's drop and it ended well.
func wasDropped(in Inputs, name string) bool {
	a := in.Activity
	return a.OK() && !a.V.Running && a.V.ExitCode != nil && *a.V.ExitCode == 0 && (a.V.Action == dropKind+":"+name || a.V.Action == dropForceKind+":"+name)
}

// unknownOr is the second question's reason before any refusal: the report's own word, or none when it has no word.
func unknownOr(unpushed *bool) string {
	if unpushed != nil {
		return refusedUnpushed
	}
	return ""
}

// drop is the button that drops this pod, nil when none is offered.
func (p pod) drop() *Action {
	var a Action
	switch {
	case p.Dropping, p.Session != nil && p.Session.Phase == dropped:
		return nil
	case p.Session != nil && ValidPodName(p.Key):
		first := &Ask{dropQuestion, p.Name + ".", "Drop", keepIt}
		pushed := p.Session.Unpushed != nil && !*p.Session.Unpushed
		switch {
		case p.Refused != "": // dev-pod looked again and found work, or could not look, whatever the report says now: the second question opens by itself
			a = button(dropForceKind+":"+p.Key, "Drop…", toneDanger, sureAsk(p.Refused))
			a.AskNow = true
		case pushed:
			a = button(dropKind+":"+p.Key, "Drop…", toneDanger, first)
		default:
			a = button(dropForceKind+":"+p.Key, "Drop…", toneDanger, first)
			a.Then = sureAsk(unknownOr(p.Session.Unpushed))
		}
	case p.Session == nil && p.gone() && p.Machine != nil:
		a = button(removeKind+":"+p.Machine.Provider+":"+p.Machine.ID, "Drop…", toneDanger, &Ask{dropQuestion, p.Name + ".", "Drop", keepIt})
	default:
		return nil
	}
	return &a
}

// key is what tells one row from another: the provider's name, else the row's own.
func (p pod) key() string {
	switch {
	case p.Key != "":
		return p.Key
	case p.Machine != nil:
		return p.Machine.Name
	}
	return p.Name
}

// detailLines are what a click on the row shows: the machine with its provider and price, and what a session has not pushed.
func (p pod) detailLines() []string {
	lines := []string{"Not in the provider's list"}
	if m := p.Machine; m != nil {
		what := m.Card + " pod"
		if m.Card == sources.UnknownCard {
			what = "CPU pod"
		}
		lines = []string{what + " · " + providerName(m.Provider) + " · " + price(m.CostsPerHour()) + "/h"}
	}
	if p.Session != nil && p.Session.Phase != dropped {
		lines = append(lines, p.Session.unpushedWords())
	}
	return lines
}

// price is an hourly price in the cents the provider quotes: Hourly's extra digit only where a cent is too coarse.
func price(perHour float64) string {
	if perHour >= 0.01 {
		return fmt.Sprintf("$%.2f", perHour)
	}
	return Hourly(perHour)
}
