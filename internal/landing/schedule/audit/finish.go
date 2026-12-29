package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// noPod is the reason a record gives for a run that found no free pod.
const noPod = "no pod"

func (t *Task) readAnswer() (Answer, bool) {
	var a Answer
	data, err := os.ReadFile(filepath.Join(t.Answer, AnswerName))
	return a, err == nil && json.Unmarshal(data, &a) == nil
}

// Finish reads the ended job's answer. An answer an earlier run left is no answer: the run failed.
func (t *Task) Finish(ctx context.Context, job daemon.Job, _ time.Time) (schedule.Outcome, error) {
	t.dirty = true
	a, ok := t.readAnswer()
	if !ok || !a.madeBy(job.Started) {
		code := "unknown"
		if job.ExitCode != nil {
			code = fmt.Sprint(*job.ExitCode)
		}
		cause := fmt.Sprintf("the job ended (exit status %s) without an answer of its own", code)
		return t.failed(a, cause, nil, nil), nil
	}
	switch {
	case a.NoPod != "":
		return schedule.Outcome{Result: schedule.ResultRefused, Cost: 0.0, Fields: map[string]any{"reason": noPod + ": " + a.NoPod, "card": a.Card},
			Line: fmt.Sprintf("%s: no free pod; nothing paid, tried again tomorrow", t.Name)}, nil
	case a.Refused != "":
		return schedule.Outcome{Result: schedule.ResultRefused, Cost: 0.0, Fields: map[string]any{"reason": a.Refused, "card": a.Card},
			Line: fmt.Sprintf("%s: refused, nothing paid (%s); tried again tomorrow", t.Name, a.Refused)}, nil
	case a.Result == nil:
		return t.failed(a, orNone(a.Cause), nil, nil), nil
	}
	r := a.Result
	issues := t.fileDropped(ctx, *r)
	if r.Status != mapcaretaker.StatusPR || r.PR == 0 {
		cause := strings.Trim(r.Cause+": "+r.Reason, ": ")
		if r.Status == mapcaretaker.StatusPR {
			cause = "the result says a pull request was opened and names none"
		} else if r.Status == mapcaretaker.StatusTrial {
			cause = "the job ran a trial: nothing was pushed or opened"
		}
		return t.failed(a, cause, r, issues), nil
	}
	fields := resultFields(a, r, issues)
	fields["link"] = r.URL
	return schedule.Outcome{Result: resultOK, Cost: cost2(a), Ref: r.Branch, Fields: fields,
		Line: fmt.Sprintf("%s: PR #%d opened for %s (%s)%s", t.Name, r.PR, strings.Join(r.Cards, ", "), r.URL, leftOutNote(*r))}, nil
}

func cost2(a Answer) any {
	if a.CostUSD == nil {
		return nil
	}
	return *a.CostUSD
}

// resultFields are the fields a record keeps of what the audit made, beside the scheduler's own.
func resultFields(a Answer, r *mapcaretaker.Result, issues map[string]string) map[string]any {
	return map[string]any{"branch": r.Branch, "pr": r.PR, "head": r.Head, "cards": r.Cards, "reviewed": r.Reviewed, "judged": r.Judged,
		"changed": r.Changed, "dropped": r.Dropped, "new_cards": r.NewCards, "counts": r.Counts, "dropped_issues": issues,
		"harness": r.Harness, "model": r.Model, "model_usd": r.ModelUSD, "card": a.Card}
}

// failed is a run that ended with no pull request: it counts, and is the cost it was told it had (nil: not known).
func (t *Task) failed(a Answer, cause string, r *mapcaretaker.Result, issues map[string]string) schedule.Outcome {
	out := schedule.Outcome{Result: resultFailed, Cost: cost2(a), Line: fmt.Sprintf("%s: failed: %s", t.Name, cause),
		Fields: map[string]any{"cause": cause, "card": a.Card}}
	if r != nil {
		out.Ref = r.Branch
		for k, v := range resultFields(a, r, issues) {
			out.Fields[k] = v
		}
	}
	return out
}

// leftOutNote is what a result line adds when the audit left a card out.
func leftOutNote(r mapcaretaker.Result) string {
	if len(r.Dropped) == 0 {
		return ""
	}
	return "; left out: " + strings.Join(r.Dropped, ", ")
}

// fileDropped files one issue for each card the audit left out, none a second while one is open. A tracker failure is
// said and does not hide the run's outcome: the card is dropped again at its next audit.
func (t *Task) fileDropped(ctx context.Context, r mapcaretaker.Result) map[string]string {
	filed := map[string]string{}
	for _, card := range r.Dropped {
		why := ""
		for _, l := range r.LeftOut {
			if l.What == "card" {
				why = l.Why
			}
		}
		if !t.issuesRead {
			open, err := schedule.Within(ctx, t.Tracker.Open)
			if err != nil {
				t.tell(fmt.Sprintf("%s: no issue filed for the card left out, %s: %v", t.Name, card, err))
				continue
			}
			t.issues, t.issuesRead = open, true
		}
		id, err := t.file(ctx, droppedTitle(card, why)+t.Suffix, droppedBody(card, why))
		if err != nil {
			t.tell(fmt.Sprintf("%s: no issue filed for the card left out, %s: %v", t.Name, card, err))
			continue
		}
		filed[card] = id
	}
	return filed
}
