package prmarker

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// The exchange of a machine with no pool login and the answering service, as comments on the pull request. Each
// comment ends with a hidden marker named after the cost marker (m.Name + "-request", "-started", "-notrun"); a
// result is the cost marker itself. A comment counts only when one of m's logins wrote it, with the marker as its last
// line, for the head asked about: anyone can comment on a public PR. Nothing but a plan key, a head, a headline,
// counts, a cost, a run id and a short fixed reason goes into any of them.

var headRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ValidHead is whether head is a full commit id, the only form a request or an answer names.
func ValidHead(head string) bool { return headRe.MatchString(head) }

func (m Marker) text(visible, name string, fields map[string]any) string {
	data, _ := json.Marshal(fields)
	return visible + "\n\n<!-- " + m.Name + "-" + name + ": " + string(data) + " -->"
}

// RequestText asks the answering service for the review of plan's branch at head: the plan key and the head only.
func (m Marker) RequestText(plan, head string) string {
	return m.text(fmt.Sprintf("Review requested for `%s` at `%s`; the answering service replies here.", plan, head[:7]),
		"request", map[string]any{"plan": plan, "head": head})
}

// StartedText says the answering service took the head's one run.
func (m Marker) StartedText(head string) string {
	return m.text(fmt.Sprintf("Review started on `%s`. This head's one run is used, whatever follows.", head[:7]),
		"started", map[string]any{"head": head})
}

// NotRunText says the review did not run. reason is a fixed short phrase of the service's, never text of the run: the
// comment is public.
func (m Marker) NotRunText(head, reason string) string { return m.NotRunFor(head, reason, 0) }

// NotRunFor is NotRunText that settles only the request with this id (comment id): a later request for the same head is
// its own. No id (0) answers every request of the head, as an older note does.
func (m Marker) NotRunFor(head, reason string, request int64) string {
	fields := map[string]any{"head": head, "reason": SafeReason(reason)}
	if request != 0 {
		fields["request"] = request
	}
	return m.text("**Review: not run: "+SafeReason(reason)+"**", "notrun", fields)
}

// SafeReason is a reason made fit to print: printable characters on one line, at most 120 of them. What a comment says
// is text, never an instruction.
func SafeReason(reason string) string {
	var b strings.Builder
	for _, r := range strings.Join(strings.Fields(reason), " ") {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	if runes := []rune(b.String()); len(runes) > 120 {
		return string(runes[:120])
	}
	return b.String()
}

// Answer is what the answering service has said about a head.
type Answer struct {
	Started   bool
	StartedAt time.Time // when the started note was posted; zero when GitHub gave no time
	NotRun    bool
	Reason    string // untrusted: print it, never act on it
	Cost      *Cost  // the run's marker: a result, or a run that leased a pod and did not run
}

// Answered reads the answers for head (a full commit id) in comments; the first of each kind counts.
func (m Marker) Answered(comments []githubapp.Comment, head string) Answer {
	return m.AnsweredRequest(comments, head, 0)
}

// AnsweredRequest is Answered for the request with this comment id (0: any): a "not run" note that names another request
// of the head is not its answer. A note that names none (an older one) answers every request.
func (m Marker) AnsweredRequest(comments []githubapp.Comment, head string, request int64) Answer {
	var a Answer
	for _, c := range comments {
		if _, ok := m.forHead(c, "started", head); ok && !a.Started {
			a.Started, a.StartedAt = true, c.CreatedAt
		}
		if fields, ok := m.forHead(c, "notrun", head); ok && !a.NotRun {
			var f struct {
				Reason  string `json:"reason"`
				Request int64  `json:"request"`
			}
			_ = json.Unmarshal(fields, &f)
			if request != 0 && f.Request != 0 && f.Request != request {
				continue
			}
			a.NotRun, a.Reason = true, SafeReason(f.Reason)
		}
		if cost, ok := m.Cost(c, head); ok && a.Cost == nil {
			a.Cost = &cost
		}
	}
	return a
}

// LastRequest is the index of the newest request for head by one of m's logins; false when there is none.
func (m Marker) LastRequest(comments []githubapp.Comment, head string) (int, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		if _, ok := m.forHead(comments[i], "request", head); ok {
			return i, true
		}
	}
	return 0, false
}

// FirstRequest is the index of the oldest request for head by one of m's logins; false when there is none.
func (m Marker) FirstRequest(comments []githubapp.Comment, head string) (int, bool) {
	for i, c := range comments {
		if _, ok := m.forHead(c, "request", head); ok {
			return i, true
		}
	}
	return 0, false
}

// forHead is the marker called name of c when it names head (which may be abbreviated).
func (m Marker) forHead(c githubapp.Comment, name, head string) (json.RawMessage, bool) {
	fields, ok := m.Fields(c, m.Name+"-"+name)
	if !ok {
		return nil, false
	}
	var f struct {
		Head string `json:"head"`
	}
	if json.Unmarshal(fields, &f) != nil || head == "" || !strings.HasPrefix(f.Head, head) {
		return nil, false
	}
	return fields, true
}
