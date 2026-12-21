package sources

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// podRecordText is a record as the pod pool writes it, ended at the given UTC second of a day.
func podRecordText(pod, why, ended string) string {
	return fmt.Sprintf(`{"v":1,"pod":%q,"kind":"review","provider":"vast","price_per_hour":0.5,"asked":"2026-12-01T00:00:00Z","ended":%q,"why":%q,"rent_usd":0.3,
 "uses":[{"plan":"plan-9-x","run":"20261201-000100-review-1","origin":{"by":"daemon","for":"PR #9"},"granted":"2026-12-01T00:01:00Z","cost_usd":0.1}]}`, pod, ended, why)
}

func podStore(month string, names ...string) (*fakeGit, string) {
	f := &fakeGit{answers: map[string]string{}}
	var list []string
	for _, n := range names {
		list = append(list, "ci-logs/pods/"+month+"/"+n+".json\t300")
	}
	f.answers["list ci-logs/pods/"+month+"/"] = strings.Join(list, "\n")
	return f, month
}

// Claim: the newest 100 records are read, across a month's boundary and each once; a record that is not a record or whose rental
// failed is left out, one folder that cannot be listed is "can't tell", and the vast pool name is the monitor's.
func TestTheNewest100PodRecordsAreReadAcrossTheMonthsBoundaryEachOnce(t *testing.T) {
	f := &fakeGit{answers: map[string]string{}}
	var newer, older []string
	for i := 0; i < 60; i++ { // 60 in January, 60 in December: the newest 100 take 40 of December's
		dec, nov := fmt.Sprintf("202701%02d-100000-pod-d%d", i%28+1, i), fmt.Sprintf("202612%02d-100000-pod-n%d", i%28+1, i)
		newer, older = append(newer, "ci-logs/pods/2027-01/"+dec+".json\t9"), append(older, "ci-logs/pods/2026-12/"+nov+".json\t9")
		f.answers["get ci-logs/pods/2027-01/"+dec+".json"] = podRecordText(fmt.Sprintf("pod-d%d", i), "idle", fmt.Sprintf("2027-01-%02dT10:00:00Z", i%28+1))
		f.answers["get ci-logs/pods/2026-12/"+nov+".json"] = podRecordText(fmt.Sprintf("pod-n%d", i), "idle", fmt.Sprintf("2026-12-%02dT10:00:00Z", i%28+1))
	}
	f.answers["list ci-logs/pods/2027-01/"] = strings.Join(newer, "\n") + "\nci-logs/pods/2027-01/notes.txt\t1"
	f.answers["list ci-logs/pods/2026-12/"] = strings.Join(older, "\n")
	f.answers["get ci-logs/pods/2027-01/20270128-100000-pod-d27.json"] = "{not json"
	f.answers["get ci-logs/pods/2027-01/20270128-100000-pod-d55.json"] = podRecordText("pod-d55", "rental failed", "2027-01-28T10:00:00Z")
	source := PodRecordsSource("acme", "o/r", f.store, func() time.Time { return time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC) })
	got, err := source.Read()
	records := got.(PodRecords).Records
	if err != nil || len(records) != 98 || got.(PodRecords).Repo != "o/r" { // 100 newest, two left out
		t.Fatalf("%d records, %v", len(records), err)
	}
	if records[0].Ended.Before(records[97].Ended) || records[0].Provider != "vastai" || records[0].Uses[0].Origin.For != "PR #9" {
		t.Errorf("newest first, with the lease's origin and the monitor's name for the provider: %+v ... %+v", records[0], records[97])
	}
	var gets int
	for _, c := range f.calls {
		if strings.HasPrefix(c, "get ") {
			gets++
		}
	}
	if _, err := source.Read(); err != nil {
		t.Fatal(err)
	}
	again := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "get ") {
			again++
		}
	}
	if gets != 100 || again != gets {
		t.Errorf("each record is read once: %d reads, then %d", gets, again)
	}
	f.failing = map[string]bool{"list ci-logs/pods/2026-12/": true}
	if _, err := source.Read(); err == nil {
		t.Error("a folder that cannot be listed is can't tell")
	}
}
