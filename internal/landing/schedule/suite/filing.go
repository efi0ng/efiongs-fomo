package suite

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// splitFlaky is the tests that failed twice with every known-flaky one left out, by the list the tested commit has, as
// of the day the run was judged: never the day of the filing, so a tracker outage across an entry's last day does not
// change what is blamed. When the list cannot be read the tests stay named and the issue says so.
func (t *Task) splitFlaky(ctx context.Context, red *verdict) (escaped, flaky []string, unread bool) {
	if red.split != nil {
		return red.split.escaped, red.split.flaky, false
	}
	judged := red.judged
	if _, err := time.Parse(time.DateOnly, judged); err != nil {
		judged = dayOf(t.Now()) // a record with no start day
	}
	ref := red.commit
	if ref == "" {
		ref = red.head
	}
	entries, err := schedule.Within(ctx, func(ctx context.Context) ([]quality.Flaky, error) { return t.Source.KnownFlaky(ctx, ref) })
	if err != nil {
		return red.tests, nil, true
	}
	excused := map[string]bool{}
	for _, e := range entries {
		if last, err := e.LastDay(); err == nil && judged <= last {
			excused[e.Test] = true
		}
	}
	for _, test := range red.tests {
		if excused[test] {
			flaky = append(flaky, test)
		} else {
			escaped = append(escaped, test)
		}
	}
	red.split = &split{escaped, flaky}
	return escaped, flaky, false
}

// file files a red run, once; the record says what became of it (filing.json), "not filed" when the tracker failed. An
// issue the tracker gave is kept as a receipt until it is on the log store, and only that write is tried again.
func (t *Task) file(ctx context.Context, red *verdict) string {
	if !red.recorded && red.record != nil {
		if err := t.put(ctx, landing.RecordKey(t.Prefix, red.runID, true), string(red.record.Indented())); err != nil {
			t.Say(fmt.Sprintf("the job record of %s could not be written to the log store: %v", red.runID, err))
		} else {
			red.recorded = true
		}
	}
	made := t.receipts[red.runID]
	if made == nil {
		issue, err := t.issueFor(ctx, red)
		if err != nil {
			made = &filing{Note: fmt.Sprintf("not filed: %v", err)}
		} else {
			made = &filing{Issue: &issue}
			t.receipts[red.runID] = made
		}
	}
	if !made.same(red.filing) { // a note already on the log store is not written again by each pass
		data, _ := json.MarshalIndent(made, "", "  ")
		if err := t.put(ctx, t.key(scheduledFolder, red.runID, "filing.json"), string(data)+"\n"); err != nil {
			t.Say(fmt.Sprintf("the filing of %s could not be recorded on the log store: %v", red.runID, err))
		} else {
			red.filing = made
		}
	}
	if made.Issue != nil && made.same(red.filing) && red.recorded {
		t.unfiled = slices.DeleteFunc(t.unfiled, func(v *verdict) bool { return v == red })
		delete(t.receipts, red.runID)
		t.filed[red.runID] = true
	}
	head := "red run " + red.runID + ": "
	if made.Issue == nil {
		return head + made.Note
	}
	if !made.same(red.filing) {
		return head + "filed as " + *made.Issue + "; the record is not written yet"
	}
	return head + "filed as " + *made.Issue
}

// issueFor files the run through the tracker; a crash is an error, so the filing is tried again from the record.
func (t *Task) issueFor(ctx context.Context, red *verdict) (issue string, err error) {
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("the filing crashed: %v", crash)
		}
	}()
	var lastGreen string
	for _, v := range t.copy().verdicts(t.Target) {
		if v.outcome == "verified" && v.runID < red.runID {
			lastGreen = v.head
			break
		}
	}
	escaped, flaky, unread := t.splitFlaky(ctx, red)
	landings := t.landings(ctx, lastGreen, red.head)
	return t.fileRed(ctx, redRun{runID: red.runID, head: red.head, target: red.target, tests: escaped, cause: red.cause, knownFlaky: flaky, listUnread: unread},
		landings, lastGreen)
}
