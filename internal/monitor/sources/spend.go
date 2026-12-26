package sources

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

// Limits are the daily limits the settings give, in US dollars; 0 is no limit set.
type Limits struct{ Spend, Model float64 }

// SpendToday is today's pod runs of one repository by kind (UTC day); Spent is all kinds. The Monitor shows one total for every project.
type SpendToday struct {
	Project string
	Day     string
	Spent   float64
	Kinds   []results.Spend
	// ScheduledUnread is set when a scheduled run's record of today may not have been fetched: that kind is then not known and Spent
	// lacks some of it.
	ScheduledUnread bool
	Cap             float64 // the daily spend limit when the reading was made: where the bar turns red; it never stops a run

	// ModelCap is the daily model limit (0 when none is set). What the models cost is in the pods' records (modelspend.go).
	ModelCap float64
}

// ReadSpend is the day's cost from the Apps' comments since midnight UTC and, when ci-logs can be read, the scheduled full runs' job
// records, which no comment names. scheduled is nil for a project with no log store; it is given the same now, so that both mean one UTC
// day, and says whether it could fetch that day's records.
func ReadSpend(g *GitHub, now time.Time, scheduled func(time.Time) ([]results.Record, bool)) (SpendToday, error) {
	c, err := g.api()
	if err != nil {
		return SpendToday{}, err
	}
	day := now.UTC().Format("2006-01-02")
	comments, err := getAll[results.Comment](g, c, "/repos/"+g.Repo.Repository+"/issues/comments?since="+day+midnight)
	if err != nil {
		return SpendToday{}, err
	}
	var records []results.Record
	fetched := true
	if scheduled != nil {
		records, fetched = scheduled(now)
	}
	kinds, err := results.DaySpend(day, comments, records, g.Repo.Bots)
	if err != nil {
		return SpendToday{}, unavailable("a cost marker wasn't understood")
	}
	return SpendToday{Project: g.Repo.Project, Day: day, Spent: results.Total(kinds), Kinds: kinds, ScheduledUnread: !fetched}, nil
}

// SpendSource asks every 5 minutes and when a merge run ends. The limits are the settings', which are read when the Monitor starts.
func SpendSource(g *GitHub, now func() time.Time, scheduled func(time.Time) ([]results.Record, bool), limits Limits) Source {
	return Named{N: SourceName("spend", g.Repo.Project), L: "Today's pod runs", Do: func() (any, error) {
		spend, err := ReadSpend(g, now(), scheduled)
		spend.Cap, spend.ModelCap = limits.Spend, limits.Model
		return spend, err
	}}
}
