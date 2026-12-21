package sources

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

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
	f.answers["list ci-logs/sweeps/"] += "\nci-logs/sweeps/map-audit/20261230-100000.json\t9"
	f.answers["get ci-logs/sweeps/map-audit/20261230-100000.json"] = `{"sweep": "map-audit", "run_id": "20261230-100000", "started": "2026-12-30T10:00:00+00:00", "result": "ok", "cost_usd": 0.3, "pr": 7, "cards": ["a.md"]}`
	got, err := SweepsSource("acme", f.store).Read()
	records := got.(Sweeps).Records
	if err != nil || len(records) != 30 || records[0].Sweep != "map-audit" || records[0].PR != 7 || *records[0].CostUSD != 0.3 {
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

func TestOnlyTheMapAuditsSweepRecordsJoinTheScheduledRunsInTheDaysSpend(t *testing.T) {
	f := &fakeGit{answers: map[string]string{
		"list ci-logs/scheduled/":                            "ci-logs/scheduled/20261207-020000-abc/job.json\t9",
		"get ci-logs/scheduled/20261207-020000-abc/job.json": `{"run_id": "20261207-020000-abc", "started_utc": "2026-12-07T02:00:00Z", "cost_usd": 0.4, "scheduled": true}`,
		"list ci-logs/sweeps/map-audit/":                     "ci-logs/sweeps/map-audit/20261207-110000.json\t9",
		"get ci-logs/sweeps/map-audit/20261207-110000.json":  `{"sweep": "map-audit", "run_id": "20261207-110000", "started": "2026-12-07T11:00:00+00:00", "result": "ok", "cost_usd": 0.3}`}}
	got, read := SpendRecords(f.store)()
	if !read || len(got) != 2 || got[1].Day() != "2026-12-07" || got[1].CostUSD != 0.3 || got[0].CostUSD != 0.4 {
		t.Errorf("the suite's job record and the audit's sweep record: %+v", got)
	}
	for _, call := range f.calls {
		if strings.Contains(call, "sweeps/full-suite") || strings.Contains(call, "sweeps/downloads") {
			t.Errorf("the suite's sweep record would count its run twice: %s", call)
		}
	}
	f.failing = map[string]bool{"list ci-logs/sweeps/map-audit/": true}
	if got, read := SpendRecords(f.store)(); len(got) != 1 || read {
		t.Errorf("an audit folder that cannot be read adds nothing, and says so: %+v", got)
	}
	f.failing = map[string]bool{"list ci-logs/scheduled/": true}
	if got, read := SpendRecords(f.store)(); got != nil || read {
		t.Error("ci-logs unreadable is no records at all, so the comments' kinds still count")
	}
}

func TestASweepsRunningTimeIsFromStartedToEndedAndNoneWhileItRunsOrWhenATimeCannotBeRead(t *testing.T) {
	for _, c := range []struct {
		started, ended string
		want           any
	}{
		{"2026-12-11T03:00:00+00:00", "2026-12-11T03:12:05.5+00:00", 725.5},
		{"2026-12-11T03:00:00+00:00", "", nil},
		{"yesterday", "2026-12-11T03:12:05+00:00", nil},
		{"2026-12-11T03:00:00+00:00", "2026-12-11T02:00:00+00:00", nil},
	} {
		var got any
		if s := (SweepRecord{Started: c.started, Ended: c.ended}).Seconds(); s != nil {
			got = *s
		}
		if got != c.want {
			t.Errorf("%s to %q: %v, want %v", c.started, c.ended, got, c.want)
		}
	}
	f := sweepStore(1)
	f.answers["get ci-logs/sweeps/downloads/20261201-030000.json"] = `{"sweep": "downloads", "run_id": "20261201-030000", "started": "2026-12-01T03:00:00+00:00", "ended": "2026-12-01T03:01:00+00:00", "result": "ok"}`
	got, err := SweepsSource("acme", f.store).Read()
	if s := got.(Sweeps).Records[0].Seconds(); err != nil || s == nil || *s != 60 {
		t.Errorf("the record's ended is read: %v, %v", s, err)
	}
}

func TestAMapAuditsModelDollarsAreLeftOutOfItsCostInThePodRuns(t *testing.T) {
	f := &fakeGit{answers: map[string]string{
		"list ci-logs/scheduled/":                           "",
		"list ci-logs/sweeps/map-audit/":                    "ci-logs/sweeps/map-audit/20261207-110000.json\t9\nci-logs/sweeps/map-audit/20261206-110000.json\t9",
		"get ci-logs/sweeps/map-audit/20261207-110000.json": `{"sweep": "map-audit", "run_id": "20261207-110000", "started": "2026-12-07T11:00:00+00:00", "result": "ok", "cost_usd": 0.5, "model_usd": 0.3, "harness": "pi", "model": "gpt-5.2"}`,
		"get ci-logs/sweeps/map-audit/20261206-110000.json": `{"sweep": "map-audit", "run_id": "20261206-110000", "started": "2026-12-06T11:00:00+00:00", "result": "ok", "cost_usd": 0.4}`}}
	records, _ := SpendRecords(f.store)()
	if len(records) != 2 || records[0].CostUSD != 0.2 || records[1].CostUSD != 0.4 {
		t.Fatalf("the pod's part of a new record, the whole cost of an older one that cannot be split: %+v", records)
	}
}

func TestTheSharedSampleOfAMapAuditsSweepRecordReadsWithItsModelCostHarnessAndModel(t *testing.T) {
	var r SweepRecord
	if err := json.Unmarshal([]byte(formats.Sample(t, "map-audit-sweep.json")), &r); err != nil {
		t.Fatal(err)
	}
	if r.ModelUSD == nil || *r.ModelUSD != 0.3 || r.Harness != "pi" || r.Model != "gpt-6.2-sol" || r.CostUSD == nil || *r.CostUSD != 0.5 || !r.AuditPod() || r.PR != 12 || len(r.Cards) != 2 {
		t.Errorf("the record the Python writer's sample holds: %+v", r)
	}
}
