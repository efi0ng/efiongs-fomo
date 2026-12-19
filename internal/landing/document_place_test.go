package landing

import (
	"context"
	"testing"
)

func TestARecordIsSavedInTheProjectsPlaceOfTheLogStoreAndAtTheRootForADot(t *testing.T) {
	for _, c := range []struct {
		place      string
		verifyOnly bool
		want       string
	}{
		{".", false, "jobs/run-1.json"},
		{"", false, "jobs/run-1.json"},
		{".", true, "scheduled/run-1/job.json"},
		{"proj", false, "proj/jobs/run-1.json"},
		{"proj", true, "proj/scheduled/run-1/job.json"},
		{"a/b/", true, "a/b/scheduled/run-1/job.json"},
	} {
		d := NewDocument("plan", "wip/plan", "main", false, c.verifyOnly, c.verifyOnly, "2026-12-19T03:00:00Z")
		runID := "run-1"
		d.RunID = &runID
		store := &recordStore{files: map[string]string{}}
		d.Save(context.Background(), store, c.place, t.TempDir(), func(string) {})
		if _, ok := store.files[c.want]; !ok || len(store.files) != 1 {
			t.Errorf("place %q, scheduled %v: saved %v, want %s", c.place, c.verifyOnly, store.files, c.want)
		}
	}
}
