package suite

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// Title is the title of the one issue a red scheduled run files, and the mark by which an open issue is found again.
const Title = "Scheduled full suite red"

// redRun is a red run as the issue tells it.
type redRun struct {
	runID, head, target string
	tests               []string // the tests that failed twice and are not known flaky; none for a run that could not judge, told by cause
	cause               string
	knownFlaky          []string
	listUnread          bool
}

// landed is a landing since the last green run, by what its job record says: a nil scope means there is no record.
type landed struct {
	plan  string
	scope *string
	tests []string
}

// covers says whether the landing's scope ran the test: full, or a scope naming the test's file.
func (l landed) covers(test string) bool {
	file, _, _ := strings.Cut(test, "::")
	return deref(l.scope) == "full" || slices.Contains(l.tests, file)
}

// line is one landing by what is known of it: no job record means its scope is unknown and nothing is said of what it
// tested; otherwise the failed tests its scope left out.
func (l landed) line(tests []string) string {
	if l.scope == nil {
		return fmt.Sprintf("- `%s`: scope unknown (no job record)", l.plan)
	}
	var out []string
	for _, test := range tests {
		if !l.covers(test) {
			out = append(out, "`"+test+"`")
		}
	}
	left := "no failed test named"
	switch {
	case len(out) > 0:
		left = "left out " + strings.Join(out, ", ")
	case len(tests) > 0:
		left = "left out none of the failed tests"
	}
	return fmt.Sprintf("- `%s` (scope %s): %s", l.plan, *l.scope, left)
}

func quoted(tests []string) string {
	var b []string
	for _, t := range tests {
		b = append(b, "`"+t+"`")
	}
	return strings.Join(b, ", ")
}

// body is the issue's text. Nothing is claimed beyond what the records show.
func body(red redRun, landings []landed, lastGreen string) string {
	where := fmt.Sprintf("`%s` at `%s` (run `%s` under `scheduled/` on `ci-logs`)", red.target, red.head[:min(7, len(red.head))], red.runID)
	since := "the start of the records"
	if lastGreen != "" {
		since = "`" + lastGreen[:min(7, len(lastGreen))] + "`"
	}
	var top string
	if len(red.tests) > 0 {
		var list []string
		for _, test := range red.tests {
			list = append(list, "- `"+test+"`")
		}
		top = fmt.Sprintf("The scheduled full suite on %s failed on the rerun too:\n\n%s", where, strings.Join(list, "\n"))
	} else {
		cause := red.cause
		if cause == "" {
			cause = "not recorded"
		}
		top = fmt.Sprintf("The scheduled full suite could not judge %s: it ended red with no test that failed twice and is not known flaky "+
			"(a collection error, a timeout or no rerun), so no test is named as escaped.\n\nCause: %s", where, cause)
	}
	if len(red.knownFlaky) > 0 {
		top += "\n\nKnown flaky, so not named as escaped: " + quoted(red.knownFlaky)
	}
	if red.listUnread {
		top += "\n\nThe known-flaky list could not be read, so a known-flaky test may be named above."
	}
	var lines []string
	for _, l := range landings {
		lines = append(lines, l.line(red.tests))
	}
	named := strings.Join(lines, "\n")
	if named == "" {
		named = "none recorded"
	}
	return fmt.Sprintf("%s\n\nLandings since the last green scheduled run (%s):\n%s", top, since, named)
}

// alreadyFiled is the open issue that already names the run (in its text or a comment), so that a restart after a
// filing whose receipt was lost does not file it again.
func alreadyFiled(issues []Issue, runID string) *Issue {
	for i := range issues {
		if strings.Contains(issues[i].Title, Title) && strings.Contains(issues[i].Text, runID) {
			return &issues[i]
		}
	}
	return nil
}

// landings are the landings merged after since up to head, each with the scope its job record names. A landing whose
// record cannot be read has no scope, and a history that cannot be read has no landings: the issue says so.
func (t *Task) landings(ctx context.Context, since, head string) []landed {
	if since == "" {
		return nil
	}
	merges, err := schedule.Within(ctx, func(ctx context.Context) ([]Merge, error) { return t.Source.Merges(ctx, since, head) })
	if err != nil {
		t.Say("the landings since the last green run could not be read: " + err.Error())
		return nil
	}
	var byHead map[string]string
	var landings []landed
	for _, m := range merges {
		runID := m.RunID
		if runID == "" {
			if byHead == nil {
				byHead = t.runsByHead(ctx)
			}
			runID = byHead[m.BranchHead]
		}
		l := landed{plan: m.Plan}
		if runID != "" {
			if record, ok := t.jobRecord(ctx, runID); ok {
				l.scope, l.tests = record.Scope, record.SelectedTests
			}
		}
		landings = append(landings, l)
	}
	return landings
}

// runsByHead are the newest passing runs of each branch head, from the job records on the log store; empty when they cannot be read.
func (t *Task) runsByHead(ctx context.Context) map[string]string {
	_, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, t.Store.Sync(ctx, t.key("jobs"), filepath.Join(t.Folder, "jobs"), "*.json")
	})
	if err != nil {
		return map[string]string{} // the scope stays unknown for records not in the copy, as for a missing legacy record
	}
	return quality.SuccessfulByHead(quality.JobRecords(t.Folder))
}

func (t *Task) jobRecord(ctx context.Context, runID string) (landing.Document, bool) {
	type got struct {
		text string
		ok   bool
	}
	g, err := schedule.Within(ctx, func(ctx context.Context) (got, error) {
		text, ok, err := t.Store.Get(ctx, t.key("jobs", runID+".json"))
		return got{text, ok}, err
	})
	var d landing.Document
	if err != nil || !g.ok || json.Unmarshal([]byte(g.text), &d) != nil {
		return landing.Document{}, false
	}
	return d, true
}

// fileRed files the red run: the identifier of the issue it commented on or created. It fails when the tracker cannot
// be reached or refuses; the relation to a plan's issue is best effort.
func (t *Task) fileRed(ctx context.Context, red redRun, landings []landed, lastGreen string) (string, error) {
	text := body(red, landings, lastGreen)
	issues, err := schedule.Within(ctx, t.Tracker.Open)
	if err != nil {
		return "", err
	}
	if found := alreadyFiled(issues, red.runID); found != nil {
		return found.Identifier, nil
	}
	for _, open := range issues {
		if strings.Contains(open.Title, Title) {
			_, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, t.Tracker.Comment(ctx, open.Identifier, fmt.Sprintf("Red again, run `%s`.\n\n%s", red.runID, text))
			})
			return open.Identifier, err
		}
	}
	title := fmt.Sprintf("%s: %s at %s", Title, red.target, red.head[:min(7, len(red.head))])
	identifier, err := schedule.Within(ctx, func(ctx context.Context) (string, error) { return t.Tracker.Create(ctx, title, text) })
	if err != nil {
		return "", err
	}
	for _, other := range t.related(landings) {
		if _, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, t.Tracker.Relate(ctx, identifier, other)
		}); err != nil {
			t.Say(fmt.Sprintf("%s could not be related to %s: %v", identifier, other, err))
		}
	}
	return identifier, nil
}

// related are the issues of the plans landed since the last green run, each once, in the order they landed.
func (t *Task) related(landings []landed) []string {
	if t.Team == "" {
		return nil
	}
	plan := regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(t.Team) + `-(\d+)`)
	var keys []string
	for _, l := range landings {
		if m := plan.FindStringSubmatch(l.plan); m != nil {
			if key := t.Team + "-" + m[1]; !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
	}
	return keys
}
