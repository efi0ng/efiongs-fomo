package sources

import (
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

// Claim: a project's day spend is its own comments' cost by kind, each counted once, and a scheduled run's records add to the total when
// ci-logs can be read; the limits the settings give ride along and never change the figures.
func TestADaysSpendIsTheProjectsOwnCommentsByKindAndTheScheduledRunsAddToTheTotal(t *testing.T) {
	expected := formats.Load(t)
	day := expected.DaySpend.Day
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	scheduled := func(time.Time) ([]results.Record, bool) {
		return []results.Record{{StartedUTC: "2026-12-04T03:00:00Z", CostUSD: 1.5, Scheduled: true}}, true
	}
	g, _ := githubFor(t, repoOf("app"), map[string]recorded{
		"GET " + apiRoot + "/repos/acme/app/issues/comments?since=" + day + "T00:00:00Z&per_page=100&page=1": okReply(formats.Sample(t, expected.DaySpend.Sample)),
	})
	r := ReadSafely(SpendSource(g, func() time.Time { return at }, scheduled, Limits{Spend: 5, Model: 2}))
	spend, ok := Value[SpendToday](r)
	if !ok || spend.Project != "app" || spend.Day != day || spend.Cap != 5 || spend.ModelCap != 2 {
		t.Fatalf("%+v", r)
	}
	for _, kind := range spend.Kinds {
		if want, listed := expected.DaySpend.Expected[kind.Kind]; listed && (kind.Cost != want.Cost || kind.Runs != want.Runs) {
			t.Errorf("%s: %+v, want %+v", kind.Kind, kind, want)
		}
	}
	if spend.Spent != 2.39 || spend.ScheduledUnread {
		t.Errorf("0.39 + 0.5 from the comments and 1.5 from the scheduled run: %+v", spend)
	}
	for name, row := range map[string]struct {
		scheduled func(time.Time) ([]results.Record, bool)
		unread    bool
	}{"no log store": {nil, false}, "a log store that cannot be read": {func(time.Time) ([]results.Record, bool) { return nil, false }, true}} {
		if got, err := ReadSpend(g, at, row.scheduled); err != nil || got.ScheduledUnread != row.unread {
			t.Errorf("%s: %+v %v, want unread %v", name, got, err, row.unread)
		}
	}
}
