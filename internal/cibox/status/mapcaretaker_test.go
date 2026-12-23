package status_test

import (
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// The audit's line is the one every schedule has: its last run and result, and when it is next due. A day with no pod leaves the day free (refused,
// with its reason), a failure and an ok one use it up.
func TestTheAuditsStatusLineReadsAsEveryScheduleLineDoes(t *testing.T) {
	sweep := cibox.Sweep{Name: "map-caretaker", Setting: "SWEEP_MAP_CARETAKER_DAYS", Job: "map-caretaker", Task: "map-caretaker"}
	day := func(d int, result, reason string) schedule.Record {
		r := schedule.Record{"result": result, "started": time.Date(2026, 12, d, 3, 0, 0, 0, time.UTC).Format("2006-01-02T15:04:05+00:00")}
		if reason != "" {
			r["reason"] = reason
		}
		return r
	}
	today := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		records []schedule.Record
		want    string
	}{
		"never run": {nil, "map-caretaker: never run"},
		"ok":        {[]schedule.Record{day(20, "ok", "")}, "map-caretaker: last 2026-12-20 ok, next due today"},
		"failed":    {[]schedule.Record{day(21, "failed", "")}, "map-caretaker: last 2026-12-21 failed, next due 2026-12-22"},
		"no pod":    {[]schedule.Record{day(21, "refused", "no pod: the pool is full"), day(20, "ok", "")}, "map-caretaker: last 2026-12-21 refused (no pod: the pool is full), next due 2026-12-22"},
		"running":   {[]schedule.Record{day(21, "running", "")}, "map-caretaker: running since 2026-12-21"},
	} {
		if got := status.SweepLine(sweep, 1, c.records, today); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
