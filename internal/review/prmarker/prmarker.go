// Package prmarker is a review run's cost marker on its pull request: the comment a run leaves (the headline, the cost
// and a hidden JSON marker), the guard that refuses a second paid run for a head the marker names, and the request and
// answers a machine with no pool login exchanges with the answering service (exchange.go). Nothing of the
// run but its numbers and one headline goes into a comment: the PR is public.
package prmarker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/harness"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// PR is the pull request calls this package needs; *githubapp.Client has them.
type PR interface {
	ListComments(ctx context.Context, number int) ([]githubapp.Comment, error)
	PostComment(ctx context.Context, number int, body string) error
}

// Marker is the project's marker name and the logins whose comments count.
type Marker struct {
	Name   string
	Logins []string
}

// Paid is the run id of a comment by one of m's logins whose last line is m's marker for head (a head may be
// abbreviated); "" when there is none. Another login's comment, or a marker that is not the last line, is not read.
func (m Marker) Paid(comments []githubapp.Comment, head string) string {
	for _, c := range comments {
		if cost, ok := m.Cost(c, head); ok {
			return cost.RunID
		}
	}
	return ""
}

// Cost is what a run's marker says that a reader needs: the run and whether it ran (a failure after leasing leaves one too).
type Cost struct {
	RunID string
	Ran   bool
}

// Cost reads the run's marker of c for head (which may be abbreviated); false when c is not a counted comment ending
// with this marker for head.
func (m Marker) Cost(c githubapp.Comment, head string) (Cost, bool) {
	fields, ok := m.Fields(c, m.Name)
	if !ok {
		return Cost{}, false
	}
	var f struct {
		Head  string `json:"head"`
		RunID string `json:"run_id"`
		Ran   bool   `json:"ran"`
	}
	if json.Unmarshal(fields, &f) != nil || head == "" || !strings.HasPrefix(f.Head, head) || f.RunID == "" {
		return Cost{}, false
	}
	return Cost{RunID: f.RunID, Ran: f.Ran}, true
}

// Fields is the JSON of the marker called name when c is by one of m's logins and the marker is its last line: a
// comment by anyone else, or a marker quoted above other text, is not read.
func (m Marker) Fields(c githubapp.Comment, name string) (json.RawMessage, bool) {
	return fieldsBy(c, name, m.Logins)
}

// fieldsBy is Fields for the marker called name from one of logins only.
func fieldsBy(c githubapp.Comment, name string, logins []string) (json.RawMessage, bool) {
	if !slices.Contains(logins, c.Login) {
		return nil, false
	}
	last := c.Body[strings.LastIndex(strings.TrimRight(c.Body, " \r\n"), "\n")+1:]
	found := regexp.MustCompile(`^<!-- ` + regexp.QuoteMeta(name) + `: (\{.*\}) -->$`).FindStringSubmatch(strings.TrimSpace(last))
	if found == nil {
		return nil, false
	}
	return json.RawMessage(found[1]), true
}

// Refusal is why a head must not be run again on this PR: a marker or a started note of it is there, or the comments cannot be read (then
// a paid run could repeat one). "" when the run may go on.
func (m Marker) Refusal(ctx context.Context, pr PR, number int, head string) string {
	comments, err := pr.ListComments(ctx, number)
	if err != nil {
		return fmt.Sprintf("the comments of PR #%d cannot be read, so a paid run for this head cannot be ruled out: %v", number, err)
	}
	if id := m.Paid(comments, head); id != "" {
		return fmt.Sprintf("PR #%d already has a result for this head (%s): a paid run is not repeated for a head", number, id)
	}
	if m.Answered(comments, head).Started {
		return fmt.Sprintf("PR #%d says this head's review was started: a paid run is not repeated for a head", number)
	}
	return ""
}

// Post reads the result file of a run and comments its headline, cost and marker on the PR. A run that never leased a
// pod wrote no result file and posts nothing. The note says a failed post (or an unreadable result); "" when posted.
func (m Marker) Post(ctx context.Context, pr PR, number int, resultPath string) (posted bool, note string) {
	data, err := os.ReadFile(resultPath)
	if os.IsNotExist(err) {
		return false, ""
	}
	var res result.Result
	if err == nil {
		err = json.Unmarshal(data, &res)
	}
	if err != nil {
		return false, "the result file cannot be read, so no marker was posted: " + err.Error()
	}
	if err := pr.PostComment(ctx, number, m.Comment(res)); err != nil {
		return false, fmt.Sprintf("the marker was not posted on PR #%d (the result file still guards this machine): %v", number, err)
	}
	return true, ""
}

// Comment is the comment of a run: the headline, a bullet for each note that applies, and the hidden marker. The
// marker's fields are the cost and, of a run that ran, its counts: whatever reads the day's spend needs only its name.
func (m Marker) Comment(r result.Result) string {
	lines := []string{"**" + headline(r) + "**"}
	for _, note := range append(podNotes(r), recordNote(r)) {
		if note != "" {
			lines = append(lines, "- "+note)
		}
	}
	fields := map[string]any{"run_id": r.RunID, "ran": r.Ran, "cost_usd": r.Cost.ChargedUSD, "head": r.Head,
		"model_usd": r.BilledModelUSD(), "route": orElse(r.ModelRoute, modellogin.Paid), "harness": orElse(r.Harness, harness.PI), "model": r.Model}
	if r.Ran {
		counts := map[string]any{}
		raw, _ := json.Marshal(r.Counts)
		_ = json.Unmarshal(raw, &counts)
		for k, v := range counts {
			fields[k] = v
		}
		fields["wrong_rate"], fields["model_cut"] = r.Tests.WrongRate, r.ModelSpend.Cut
	}
	marker, _ := json.Marshal(fields)
	return strings.Join(lines, "\n") + "\n\n<!-- " + m.Name + ": " + string(marker) + " -->"
}

// publicNotRun is the opening of a not-run reason a comment may give: the tool's own fixed openings only, never the text after them (it can quote the harness's output, which can hold the plan).
var publicNotRun = regexp.MustCompile(`^(?:the harness (?:failed|stopped) \(exit \d+\)|the (?:model|pod) spend cap \(\$\d+(?:\.\d+)?\)|` + regexp.QuoteMeta(harness.NoCapPrefix) + ` \((?:a step's tokens could not be read|the model has no price|no step was read)\))`)

// notRunReason is what the headline of a run that did not run says: a fixed opening of the result's reason, else that the
// reason is in the record.
func notRunReason(r result.Result) string {
	if found := publicNotRun.FindString(r.NotRun); found != "" {
		return found
	}
	return "the reason is in the record"
}

func headline(r result.Result) string {
	if !r.Ran {
		return "Review: not run: " + notRunReason(r)
	}
	// RecordNote is free text from the run (a publish error): the fixed words say it instead.
	if note := r.FindingsNote; note != "" || r.RecordNote != "" {
		return "Review: no findings written: " + orElse(note, "the record was not kept")
	}
	c := r.Counts
	return fmt.Sprintf("Review: %d confirmed bug(s) of %d found; evidence: %d shown, %d not; %d push-back point(s)",
		c.Confirmed, c.Correctness, c.EvidenceShown, c.EvidenceGaps, c.PushBack)
}

// podNotes are what the run says only when it happens: the model cut at its cap, a stop at the pod cap, a pod not
// released cleanly.
func podNotes(r result.Result) []string {
	var notes []string
	if r.ModelSpend.Cut != "" {
		notes = append(notes, fmt.Sprintf("Cut short at the model spend cap ($%.2f): the %s pass was stopped", r.ModelSpend.Cap, r.ModelSpend.Cut))
	}
	if r.ModelSpend.NoCap != "" && r.Ran { // a run that did not run says it in the headline
		notes = append(notes, fmt.Sprintf("Cut short: %s: the %s pass was stopped", r.ModelSpend.NoCap, r.ModelSpend.NoCapPass))
	}
	if r.PodCap.Stopped {
		notes = append(notes, fmt.Sprintf("Stopped at the pod cap ($%.2f)", r.PodCap.CapUSD))
	}
	if r.ReleaseError != "" {
		notes = append(notes, "The pod was not released cleanly; the pool's own timers end it")
	}
	return notes
}

func recordNote(r result.Result) string {
	if r.Published {
		return ""
	}
	return "The record was not written; the findings are not kept"
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
