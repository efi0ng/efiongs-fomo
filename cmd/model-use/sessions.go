package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"
	"github.com/efi0ng/efiongs-fomo/internal/sessionusage"

	"sort"
)

// sessionRead is one top-level harness session as a reader found it; usages are unknown (null costs) unless readable.
type sessionRead struct {
	harness     string
	id, folder  *string
	first, last *float64
	usages      []prices.Message
	readable    bool
	claimed     []string // a Claude session's counted message ids; nil for the others
}

type present struct {
	Claude   []string `json:"claude"`
	Pi       []string `json:"pi"`
	Opencode []string `json:"opencode"`
}

type sessionEntry struct {
	Harness   string                   `json:"harness"`
	ID        *string                  `json:"id"`
	Folder    *string                  `json:"folder"`
	First     *pyFloat                 `json:"first"`
	Last      *pyFloat                 `json:"last"`
	Usd       *pyFloat                 `json:"usd"`
	Unpriced  []string                 `json:"unpriced"`
	Providers *byProvider              `json:"providers"`
	Days      *orderedMap[*byProvider] `json:"days"`
	Claimed   []string                 `json:"claimed"`
	Models    modelsByName             `json:"models"`
	ModelDays map[string]modelsByName  `json:"model_days"`
}

type sessionsOutput struct {
	Now      pyFloat        `json:"now"`
	Present  present        `json:"present"`
	Sessions []sessionEntry `json:"sessions"`
}

// sessionsInput is what the account reader remembers between reads: known is `{owner Claude session id: [message
// ids]}`, held `{harness: seconds}` (a harness whose last read failed is read again from its own earlier time).
type sessionsInput struct {
	since float64
	known map[string][]string
	held  map[string]float64
}

// sessions lists the model use of each top-level harness session changed after since, oldest first. A harness that
// cannot be listed gives one entry with null costs, and null in `present` (the reporter keeps its rows).
func sessions(o options, in sessionsInput) sessionsOutput {
	paid := paidRoute(o.paidEnvFile, o.paidKey)
	since := func(harness string) float64 {
		if at, ok := in.held[harness]; ok {
			return at
		}
		return in.since
	}
	readers := []struct {
		name string
		read func() ([]sessionRead, []string, error)
	}{
		{"claude", func() ([]sessionRead, []string, error) { return claudeSessions(o.home, since("claude"), in.known) }},
		{"pi", func() ([]sessionRead, []string, error) { return piSessions(o.home, since("pi")) }},
		{"opencode", func() ([]sessionRead, []string, error) { return opencodeSessions(o.home, since("opencode")) }},
	}
	out := sessionsOutput{Now: pyFloat(float64(o.now.UnixMicro()) / 1e6), Sessions: []sessionEntry{}}
	for _, reader := range readers {
		reads, ids, err := reader.read()
		if err != nil {
			reads, ids = []sessionRead{{harness: reader.name}}, nil
		}
		switch reader.name {
		case "claude":
			out.Present.Claude = ids
		case "pi":
			out.Present.Pi = ids
		default:
			out.Present.Opencode = ids
		}
		for _, read := range reads {
			out.Sessions = append(out.Sessions, entryOf(read, o, paid))
		}
	}
	sort.SliceStable(out.Sessions, func(i, j int) bool {
		a, b := out.Sessions[i].First, out.Sessions[j].First
		if (a == nil) != (b == nil) {
			return b == nil
		}
		return a != nil && *a < *b
	})
	return out
}

// entryOf is one session's entry; a session that ran and cannot be read has null costs, never 0.
func entryOf(read sessionRead, o options, paid bool) sessionEntry {
	entry := sessionEntry{Harness: read.harness, ID: read.id, Folder: read.folder, First: floatPtr(read.first), Last: floatPtr(read.last), Unpriced: []string{}, Claimed: read.claimed}
	if read.readable {
		cost := modelCost(read.usages, o.prices, o.now, paid, true)
		usd := pyFloat(cost.Usd)
		entry.Usd, entry.Unpriced, entry.Providers, entry.Days = &usd, cost.Unpriced, cost.Providers, cost.Days
		totals := modelUse(read.usages, o.prices)
		entry.Models, entry.ModelDays = totals.Models, totals.Days
	}
	return entry
}

// sessionReads are the sessions a reader of internal/sessionusage found, as this command lists them.
func sessionReads(harness string, found []sessionusage.Session) []sessionRead {
	reads := make([]sessionRead, 0, len(found))
	for _, s := range found {
		id := s.ID
		reads = append(reads, sessionRead{harness: harness, id: &id, folder: s.Folder, first: s.First, last: s.Last, usages: s.Usages, readable: s.Readable, claimed: s.Claimed})
	}
	return reads
}
