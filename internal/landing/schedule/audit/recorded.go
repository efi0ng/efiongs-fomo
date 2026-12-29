package audit

import (
	"context"
	"errors"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

var _ daemon.AuditRecords = (*Task)(nil)

// Recorded is how the schedule's records stand for a pull request: AuditRunning while any run has not ended (the run that
// opened it is not recorded yet), AuditRecordedOK when a finished ok record names this branch and pull request, else
// NotRecorded. It reads the records again only when a run began or ended since.
func (t *Task) Recorded(ctx context.Context, now time.Time, branch string, number int) (daemon.AuditRecord, daemon.Standing, error) {
	if !t.loaded || t.dirty {
		t.load(ctx, now.UTC())
	}
	if !t.loaded {
		return daemon.AuditRecord{}, daemon.NotRecorded, errors.New("the records could not be read")
	}
	for _, r := range t.history {
		if r.Str("result") == schedule.ResultRunning {
			return daemon.AuditRecord{}, daemon.AuditRunning, nil
		}
	}
	for _, r := range t.history {
		if r.Str("result") == resultOK && r.Str("branch") == branch && whole(r["pr"]) == number {
			return daemon.AuditRecord{Head: r.Str("head"), Card: r.Str("card"), Run: r.Str("run_id")}, daemon.AuditRecordedOK, nil
		}
	}
	return daemon.AuditRecord{}, daemon.NotRecorded, nil
}

// whole is a record's number as the log store gave it back (JSON reads every number as a float) or as the task wrote it.
func whole(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}
