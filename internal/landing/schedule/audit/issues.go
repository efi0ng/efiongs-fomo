package audit

import (
	"fmt"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// The issues' titles. A person reads them, and the card a title names is the one the next audit skips while it is open.
const (
	stoppedTitle      = "Map caretaker stopped"
	shortenTitle      = "Map caretaker could not shorten "
	leftOutTitle      = "Map caretaker left out its edit to "
	leftOutSuffix     = ": acceptance check failed"
	noGoodTitleFormat = "Map caretaker has had no good run for %d days"

	// acceptanceFailed starts the reason a card is left out for failing the acceptance check (the audit's own words).
	acceptanceFailed = "the acceptance check failed"
)

func droppedTitle(card, why string) string {
	if strings.Contains(why, acceptanceFailed) {
		return leftOutTitle + card + leftOutSuffix
	}
	return shortenTitle + card
}

// cardOf is the card file name an open issue's title says the audit left out; ok is false for any other title.
func cardOf(title string) (card string, ok bool) {
	if rest, found := strings.CutPrefix(title, shortenTitle); found {
		return path.Base(rest), true
	}
	if rest, found := strings.CutPrefix(title, leftOutTitle); found {
		if card, found := strings.CutSuffix(rest, leftOutSuffix); found {
			return path.Base(card), true
		}
	}
	return "", false
}

func droppedBody(card, why string) string {
	if strings.Contains(why, acceptanceFailed) {
		return fmt.Sprintf("The map caretaker left `%s` out of its run: its edit failed the acceptance check (`map-caretaker accept`), so the edit was dropped and the card "+
			"restored to the audited head.\n\nWhy: %s\n\nNeeded: read why (a protected line, a vanished name or number, or a cited place the report did not account for); "+
			"the card is audited again later once this issue is closed, and may fail the same way. Fix the card by hand or the audit's prompt, then close this issue.", card, why)
	}
	return fmt.Sprintf("The map caretaker left `%s` out of its run: its edit could not be kept under the word limit, so it was dropped.\n\nWhy: %s\n\n"+
		"Needed: prune or split the card by hand, then close this issue; the card is not audited again until then.", card, orNone(why))
}

func orNone(s string) string {
	if s == "" {
		return "no reason recorded"
	}
	return s
}

func cost(r schedule.Record) string {
	if c, ok := r["cost_usd"].(float64); ok {
		return fmt.Sprintf("$%.2f", c)
	}
	return "not known"
}

func causeOf(r schedule.Record) string {
	for _, key := range []string{"cause", "reason"} {
		if s := r.Str(key); s != "" {
			return s
		}
	}
	return "no cause recorded"
}

func cardsOf(r schedule.Record) string {
	var cards []string
	if list, ok := r["cards"].([]any); ok {
		for _, c := range list {
			if s, ok := c.(string); ok {
				cards = append(cards, s)
			}
		}
	}
	if len(cards) == 0 {
		return "none recorded"
	}
	return strings.Join(cards, ", ")
}

func day(r schedule.Record) string { return r.Str("started")[:min(10, len(r.Str("started")))] }

// stopBody is the issue's text from the failed runs that stopped the audit, newest first.
func stopBody(name string, failures []schedule.Record) string {
	var runs []string
	for _, r := range failures {
		runs = append(runs, fmt.Sprintf("- Run `%s` (%s): %s\n  Cards: %s\n  Cost: %s; record `sweeps/%s/%s.json` in the log store",
			r.Str("run_id"), day(r), causeOf(r), cardsOf(r), cost(r), name, r.Str("run_id")))
	}
	return fmt.Sprintf("The map caretaker failed %d times in a row, so no audit runs until this issue is closed. A run that found no free pod, was refused, "+
		"was lost or was cut short by the box stopping is not counted.\n\n%s\n\nNeeded: look at the causes, fix what they name (or decide it needs a change), "+
		"then close this issue; the next audit due takes the next card.", len(failures), strings.Join(runs, "\n\n"))
}

// noGoodBody is the issue's text when no audit ended ok for the set days: the newest run's result and reason.
func noGoodBody(days int, since string, newest schedule.Record) string {
	last := "none was recorded"
	if newest != nil {
		last = fmt.Sprintf("run `%s` (%s) ended %s: %s", newest.Str("run_id"), day(newest), newest.Str("result"), causeOf(newest))
	}
	return fmt.Sprintf("No map caretaker has ended ok for %d days (the last good one: %s). The audit keeps trying each day; this issue does not stop it.\n\n"+
		"The newest run: %s.\n\nNeeded: find out why no audit ends well, then close this issue.", days, since, last)
}
