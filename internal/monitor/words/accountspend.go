package words

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The fomo-factory account's sessions: the Monitor reads them from the account's reports (sources/accountreports.go) and they
// count in today's model spend and show as History rows. No feed record is no account: nothing counted, nothing partial. The account gets
// no Now-tab row.

const accountHover = "fomo-factory account on this PC"

// accountNow is what the account is known to hold: the last reading, or, when a reading failed, what the source kept. present is false
// when there is no account.
func accountNow(in Inputs) (a sources.Account, present bool) {
	switch r := in.Account; {
	case r.Absent:
		return a, false
	case r.Pending:
		return a, true
	case r.CantTell:
		return in.AccountKept, true
	default:
		return r.V, true
	}
}

// accountModelRuns are the account's model costs for the day, by provider, from every session's figures of that day (a session that
// ran across midnight adds only its part of the day). partial: a reading not yet made; a reading that failed when nothing is known of the
// account or what is known can bill money (the stale-report rule); a reading that says something is missing (the newest report is
// partial, its working state is stale, the state file cannot be read); a session that could not be read and was last at work that day.
func accountModelRuns(in Inputs, day string) (runs []sources.ModelRun, partial bool) {
	a, present := accountNow(in)
	switch {
	case !present:
		return nil, false
	case in.Account.Pending:
		return nil, true
	case in.Account.CantTell:
		partial = !a.Known || a.Partial || a.CanBillMoney()
	default:
		partial = a.Partial
	}
	for _, s := range a.Sessions {
		if !s.Read {
			partial = partial || s.Last.IsZero() || s.Last.UTC().Format("2006-01-02") >= day
			continue
		}
		for _, id := range modelProviders {
			if p, ok := s.Days[day][id[0]]; ok {
				runs = append(runs, sources.EntryRun(id[0], p, p.Plan != nil && *p.Plan))
			}
		}
	}
	return runs, partial
}

// accountEntry is one account session as a History row: its last message, its time from first to last message, no pod, its harness,
// model provider and estimate (S for plan use).
func accountEntry(s sources.AccountSession, now time.Time) timelineEntry {
	var seconds *float64
	if sec := s.Last.Sub(s.First).Seconds(); sec >= 0 {
		seconds = &sec
	}
	b := &sources.PodBody{Harness: s.Harness, Providers: s.Providers, Days: s.Days}
	row := HistoryRow{Name: s.Name(), Note: noteSession, When: whenCell(s.Last, now), Time: timeCell(seconds, false, ""),
		Pod: HistoryCell{Text: noFigure, Hover: accountHover}, PodCost: HistoryCell{Text: noFigure, Hover: "No pod: the account on this PC"},
		Harness: codeCell(harnessWords, s.Harness), Model: modelProviderCell(modelProviderOf(b))}
	row.ModelCost = unknownCell("Not known: the session could not be read")
	if s.Read {
		row.ModelCost = modelCostCell(b, time.Time{}, s.Harness == "claude", "a model has no price")
		if b.Spend().Plan {
			row.Sub = subCell(row.ModelCost)
		}
	}
	row = headed(row)
	row.Hover += "\n" + accountHover
	return timelineEntry{at: s.Last.UTC().Format(time.RFC3339), row: row, kinds: kindPod}
}

// accountEntries are the account's sessions that have a time; a session with none (a harness the reporter could not open) has no row to put it in.
func accountEntries(in Inputs, now time.Time) []timelineEntry {
	a, _ := accountNow(in)
	var out []timelineEntry
	for _, s := range a.Sessions {
		if !s.First.IsZero() && !s.Last.IsZero() {
			out = append(out, accountEntry(s, now))
		}
	}
	return out
}
