package sources

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
)

func sweepStore(n int) *fakeGit {
	f := &fakeGit{answers: map[string]string{}}
	var list []string
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("202612%02d-030000", i+1)
		key := "ci-logs/sweeps/downloads/" + id + ".json"
		list = append(list, key+"\t120")
		f.answers["get "+key] = fmt.Sprintf(`{"sweep": "downloads", "run_id": %q, "started": "2026-12-%02dT03:00:00+00:00", "result": "ok", "cost_usd": null, "link": null, "cards": null}`, id, i+1)
	}
	f.answers["list ci-logs/sweeps/"] = strings.Join(list, "\n")
	return f
}

func TestTheSweepsSourceReadsTheNewest30RecordsNewestFirstLeavesOutOneItCannotReadAndCantTellWhenTheFolderCannotBeListed(t *testing.T) {
	f := sweepStore(31)
	f.answers["get ci-logs/sweeps/downloads/20261231-030000.json"] = "not json"
	f.answers["list ci-logs/sweeps/"] += "\nci-logs/sweeps/daily-map/20261230-100000.json\t9"
	f.answers["get ci-logs/sweeps/daily-map/20261230-100000.json"] = `{"sweep": "daily-map", "task": "map-caretaker", "run_id": "20261230-100000", "started": "2026-12-30T10:00:00+00:00", "result": "ok", "cost_usd": 0.3, "pr": 7, "cards": ["a.md"]}`
	got, err := SweepsSource("acme", f.store).Read()
	records := got.(Sweeps).Records
	if err != nil || len(records) != 30 || records[0].Sweep != "daily-map" || records[0].PR != 7 || *records[0].CostUSD != 0.3 {
		t.Fatalf("%d records, first %+v, err %v", len(records), records[0], err)
	}
	if records[1].RunID != "20261230-030000" || records[29].RunID != "20261202-030000" {
		t.Errorf("newest first, the unreadable one left out: %s ... %s", records[1].RunID, records[29].RunID)
	}
	f.failing = map[string]bool{"list ci-logs/sweeps/": true}
	if _, err := SweepsSource("acme", f.store).Read(); err == nil {
		t.Error("a folder that cannot be listed is can't tell, not no sweeps")
	}
}

func TestOnlyTheMapCaretakersSweepRecordsJoinTheScheduledRunsInTheDaysSpend(t *testing.T) {
	// The caretaker is found by its task under a sweep name the project chose; a record made before the task was written is
	// found by its old sweep name; the suite's sweep record would count its run twice, as would the record of a closed pull request
	// (no cost, no pod). A pass still running has no cost yet and counts.
	f := &fakeGit{answers: map[string]string{
		"list ci-logs/scheduled/":                            "ci-logs/scheduled/20261207-020000-abc/job.json\t9",
		"get ci-logs/scheduled/20261207-020000-abc/job.json": `{"run_id": "20261207-020000-abc", "started_utc": "2026-12-07T02:00:00Z", "cost_usd": 0.4, "scheduled": true}`,
		"list ci-logs/sweeps/":                               "ci-logs/sweeps/daily-map/20261207-120000.json\t9\nci-logs/sweeps/daily-map/20261207-130000.json\t9\nci-logs/sweeps/daily-map/20261207-110000.json\t9\nci-logs/sweeps/map-audit/20261206-110000.json\t9\nci-logs/sweeps/full-suite/20261207-030000.json\t9",
		"get ci-logs/sweeps/daily-map/20261207-120000.json":  `{"sweep": "daily-map", "task": "map-caretaker", "started": "2026-12-07T12:00:00+00:00", "result": "conflict", "cost_usd": 0}`,
		"get ci-logs/sweeps/daily-map/20261207-130000.json":  `{"sweep": "daily-map", "task": "map-caretaker", "started": "2026-12-07T13:00:00+00:00", "result": "running", "cost_usd": null}`,
		"get ci-logs/sweeps/daily-map/20261207-110000.json":  `{"sweep": "daily-map", "task": "map-caretaker", "run_id": "20261207-110000", "started": "2026-12-07T11:00:00+00:00", "result": "ok", "cost_usd": 0.3}`,
		"get ci-logs/sweeps/map-audit/20261206-110000.json":  `{"sweep": "map-audit", "run_id": "20261206-110000", "started": "2026-12-06T11:00:00+00:00", "result": "ok", "cost_usd": 0.2}`,
		"get ci-logs/sweeps/full-suite/20261207-030000.json": `{"sweep": "full-suite", "task": "suite", "run_id": "20261207-030000", "started": "2026-12-07T03:00:00+00:00", "result": "green", "cost_usd": 0.9}`}}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	got, read := SpendRecords(f.store)(at)
	if !read || len(got) != 4 || got[0].CostUSD != 0.4 || got[1].RunID+got[1].StartedUTC != "2026-12-07T13:00:00+00:00" || got[2].CostUSD != 0.3 || got[3].CostUSD != 0.2 {
		t.Errorf("the suite's job record, the task's record under the project's name and the old record with no task: %+v", got)
	}
	f.failing = map[string]bool{"list ci-logs/sweeps/": true}
	if got, read := SpendRecords(f.store)(at); len(got) != 1 || read {
		t.Errorf("a sweeps folder that cannot be read adds nothing, and says so: %+v", got)
	}
}

// Claim: the day's spend says it lacks scheduled runs when a folder cannot be listed or a record of today or the day before cannot be
// fetched or decoded, and not for an older record or one that decodes and is no record of its kind.
func TestTheDaysScheduledRecordsAreNotAllReadWhenOneOfTodayOrTheDayBeforeCannotBeFetched(t *testing.T) {
	jobs := []string{"20261207-020000-a", "20261206-020000-b", "20261205-020000-c"}
	list := ""
	for _, id := range jobs {
		list += "ci-logs/scheduled/" + id + "/job.json\t9\n"
	}
	job := func(id string) string { return "get ci-logs/scheduled/" + id + "/job.json" }
	const sweep = "get ci-logs/sweeps/daily-map/20261207-110000.json"
	for _, row := range []struct {
		fails, garbled string
		read           bool
	}{{"", "", true}, {job(jobs[0]), "", false}, {job(jobs[1]), "", false}, {job(jobs[2]), "", true}, {sweep, "", false},
		{"list ci-logs/scheduled/", "", false}, {"list ci-logs/sweeps/", "", false},
		{"", job(jobs[0]), false}, {"", job(jobs[2]), true}, {"", sweep, false}} {
		f := &fakeGit{answers: map[string]string{"list ci-logs/scheduled/": list, "list ci-logs/sweeps/": "ci-logs/sweeps/daily-map/20261207-110000.json\t9",
			sweep: "{}"}, failing: map[string]bool{row.fails: true}}
		for _, id := range jobs {
			f.answers[job(id)] = "{}"
		}
		f.answers[row.garbled] = "not json"
		if _, read := SpendRecords(f.store)(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)); read != row.read {
			t.Errorf("failing %q, garbled %q: read %v, want %v", row.fails, row.garbled, read, row.read)
		}
	}
}

func TestTheSharedSampleOfAMapCaretakersSweepRecordReadsWithItsModelCostHarnessAndModel(t *testing.T) {
	var r SweepRecord
	if err := json.Unmarshal([]byte(formats.Sample(t, "map-caretaker-sweep.json")), &r); err != nil {
		t.Fatal(err)
	}
	if r.ModelUSD == nil || *r.ModelUSD != 0.3 || r.Harness != "pi" || r.Model != "gpt-6.2-sol" || r.CostUSD == nil || *r.CostUSD != 0.5 || !r.AuditPod() || r.PR != 12 || len(r.Cards) != 2 {
		t.Errorf("the record the Python writer's sample holds: %+v", r)
	}
}

func TestARecordMadeBeforeTheTaskWasWrittenIsStillTheCaretakers(t *testing.T) {
	var r SweepRecord
	if err := json.Unmarshal([]byte(formats.Sample(t, "map-audit-sweep.json")), &r); err != nil {
		t.Fatal(err)
	}
	if r.Task != "" || !r.Caretaker() || !r.AuditPod() {
		t.Errorf("an old record with no task, under the old sweep name: %+v", r)
	}
	if (SweepRecord{Sweep: "map-audit", Task: "suite"}).Caretaker() || (SweepRecord{Sweep: "daily-map"}).Caretaker() {
		t.Error("the old name is read only when the record has no task, and no other name is the caretaker's")
	}
}

func TestTheDaysSpendKeepsTheScheduledPassAndThreeRerunsHoweverManyOtherSweepsCameAfter(t *testing.T) {
	// 4 caretaker passes, then 30 newer sweeps of another task: the later ones hide none of them.
	f := &fakeGit{answers: map[string]string{"list ci-logs/scheduled/": ""}}
	var list []string
	for i := range 34 {
		name, task, cost := "project-map", CaretakerTask, 1
		if i >= 4 {
			name, task, cost = "project-check", "check:foo", 5
		}
		id := fmt.Sprintf("20261223-03%02d00", i)
		key := "ci-logs/sweeps/" + name + "/" + id + ".json"
		list = append(list, key+"\t9")
		f.answers["get "+key] = fmt.Sprintf(`{"sweep": %q, "task": %q, "run_id": %q, "started": "2026-12-23T03:%02d:00Z", "result": "ok", "cost_usd": %d}`, name, task, id, i, cost)
	}
	f.answers["list ci-logs/sweeps/"] = strings.Join(list, "\n")
	got, read := SpendRecords(f.store)(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	if !read || len(got) != 4 {
		t.Errorf("the day's 4 caretaker passes and nothing else: %d records, read %v", len(got), read)
	}
}

func TestTheDaysSpendReadsNoSweepRecordFromBeforeTheDayBeforeToday(t *testing.T) {
	f := &fakeGit{answers: map[string]string{"list ci-logs/scheduled/": ""}}
	list := "ci-logs/sweeps/project-map/20261222-235900.json\t9\nci-logs/sweeps/project-map/20261221-235900.json\t9\nci-logs/sweeps/project-check/20261201-010000.json\t9"
	f.answers["list ci-logs/sweeps/"] = list
	f.answers["get ci-logs/sweeps/project-map/20261222-235900.json"] = `{"sweep": "project-map", "task": "map-caretaker", "run_id": "20261222-235900", "started": "2026-12-22T23:59:00Z", "result": "ok", "cost_usd": 1}`
	got, _ := SpendRecords(f.store)(time.Date(2026, 12, 23, 0, 5, 0, 0, time.UTC))
	if len(got) != 1 || slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, "20261221") || strings.Contains(c, "20261201") }) {
		t.Errorf("a pass begun just before midnight counts, and older records are not read: %d records, calls %v", len(got), f.calls)
	}
}
