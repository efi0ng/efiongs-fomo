package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The account's one cache: every session `sessions` has found, merged under a lock by whichever reporter reads next, so
// two reporters never drop each other's sessions and each session is reported once. Its shape is the one the reporter
// it replaces wrote.

// entry is one session as `sessions` printed it; fields are kept raw so nothing is lost or rounded on the way.
type entry map[string]json.RawMessage

func (e entry) text(name string) string {
	var s string
	if json.Unmarshal(e[name], &s) != nil {
		return ""
	}
	return s
}

func (e entry) number(name string) *float64 {
	var f *float64
	if json.Unmarshal(e[name], &f) != nil {
		return nil
	}
	return f
}

// object is the named field as an object, or nil when it is null or missing (a session whose cost is unknown).
func (e entry) object(name string) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(e[name], &m) != nil {
		return nil
	}
	return m
}

func (e entry) key() string {
	id := e.text("id")
	if string(e["id"]) == "null" || e["id"] == nil {
		id = "None" // the key a harness that could not be listed has always had
	}
	return e.text("harness") + ":" + id
}

type cache struct {
	ReadAt   float64            `json:"read_at"`
	Sessions map[string]entry   `json:"sessions"`
	Held     map[string]float64 `json:"held"` // a harness whose last read failed, with the time its next read starts from
}

// loadCache is the cache file; a missing or damaged file is an empty cache (everything is read again).
func loadCache(path string) cache {
	var c cache
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &c) != nil || c.Sessions == nil {
		return cache{Sessions: map[string]entry{}, Held: map[string]float64{}}
	}
	if c.Held == nil {
		c.Held = map[string]float64{}
	}
	return c
}

const replaceTries = 20 // Windows refuses the replace while another process (a scanner) has the file open

func writeCache(path string, c cache) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	part := fmt.Sprintf("%s.%d.part", path, os.Getpid())
	if err := os.WriteFile(part, data, 0o600); err != nil {
		return err
	}
	for try := 1; ; try++ {
		err = os.Rename(part, path)
		if err == nil {
			return nil
		}
		if try == replaceTries {
			os.Remove(part)
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// readResult is what `sessions` printed, as the reporter takes it. A harness whose ids are null could not be listed.
type readResult struct {
	Present  map[string][]string `json:"present"`
	Sessions []entry             `json:"sessions"`
}

// merge is the cache after a read: a harness's sessions it no longer keeps are dropped (a harness that could not be
// listed keeps its rows), and the read ones replace theirs.
func merge(c cache, r readResult, started float64) cache {
	kept := map[string]entry{}
	for key, e := range c.Sessions {
		kept[key] = e
	}
	for harness, ids := range r.Present {
		if ids == nil {
			continue
		}
		have := map[string]bool{}
		for _, id := range ids {
			have[id] = true
		}
		for key, e := range kept {
			if e.text("harness") == harness && !have[e.text("id")] {
				delete(kept, key)
			}
		}
	}
	for _, e := range r.Sessions {
		if raw, ok := e["claimed"]; e.text("harness") == "claude" && (!ok || string(raw) == "null") {
			if before := kept[e.key()]["claimed"]; len(before) > 0 && before[0] == '[' {
				e["claimed"] = before // a transcript that could not be read keeps its messages: a later fork must not claim them
			}
		}
		kept[e.key()] = e
	}
	held := map[string]float64{}
	for harness, ids := range r.Present {
		if ids == nil { // read again from before
			if at, ok := c.Held[harness]; ok {
				held[harness] = at
			} else {
				held[harness] = c.ReadAt
			}
		}
	}
	return cache{ReadAt: started, Sessions: kept, Held: held}
}

// inputOf is what the next read is given: the sessions' message owners and the harnesses to read again from before. Two
// seconds back: a file written while the last read ran.
func inputOf(c cache) sessionsInput {
	in := sessionsInput{since: max(c.ReadAt-2, 0), known: map[string][]string{}, held: map[string]float64{}}
	for _, e := range c.Sessions {
		var claimed []string
		if e.text("harness") == "claude" && json.Unmarshal(e["claimed"], &claimed) == nil && claimed != nil {
			in.known[e.text("id")] = claimed
		}
	}
	for harness, at := range c.Held {
		in.held[harness] = max(at-2, 0)
	}
	return in
}

const lockPoll = 50 * time.Millisecond

// lockCache takes the cache's lock, waiting until ctx ends; the returned func lets go.
func lockCache(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return func() { f.Close() }, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errors.New("the cache is locked")
		case <-time.After(lockPoll):
		}
	}
}

// readSessions is one in-process `sessions`, as the command prints it.
func readSessions(o options, in sessionsInput) (readResult, error) {
	line, err := encodeLine(sessions(o, in))
	if err != nil {
		return readResult{}, err
	}
	var r readResult
	err = json.Unmarshal([]byte(line), &r)
	return r, err
}

// refresh is one locked read: the cache after merging in the sessions changed since the last read, written back. A read
// that outlasts ctx is left to finish alone: it writes nothing, so it cannot disturb the next one.
func refresh(ctx context.Context, path string, now func() time.Time, read func(sessionsInput) (readResult, error)) ([]entry, error) {
	unlock, err := lockCache(ctx, path+".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c := loadCache(path)
	started := float64(now().UnixMicro()) / 1e6
	type outcome struct {
		r   readResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := read(inputOf(c))
		done <- outcome{r, err}
	}()
	select {
	case <-ctx.Done():
		return nil, errors.New("the read took too long")
	case o := <-done:
		if o.err != nil {
			return nil, o.err
		}
		merged := merge(c, o.r, started)
		if err := writeCache(path, merged); err != nil {
			return nil, err
		}
		return entriesOf(merged), nil
	}
}

func entriesOf(c cache) []entry {
	out := make([]entry, 0, len(c.Sessions))
	for _, e := range c.Sessions {
		out = append(out, e)
	}
	return out
}

// usesDay is whether the session has use on day; a session whose cost is unknown (no days) counts when its last message
// is that day or it has none.
func usesDay(e entry, day time.Time) bool {
	name := day.Format(time.DateOnly)
	days := e.object("days")
	if days == nil {
		last := e.number("last")
		return last == nil || time.Unix(int64(*last), 0).UTC().Format(time.DateOnly) == name
	}
	_, ok := days[name]
	return ok
}

// shown is the entry as sent: the totals whole (`providers` or `models`), and the by-day field only for the days in
// recent, so one long session's old days never crowd the others out.
func shown(e entry, recent map[string]bool, totals, byDay string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for _, name := range []string{"harness", "id", "folder", "first", "last", totals, byDay} {
		out[name] = json.RawMessage("null")
		if raw, ok := e[name]; ok {
			out[name] = raw
		}
	}
	if days := e.object(byDay); days != nil {
		kept := map[string]json.RawMessage{}
		for day, figures := range days {
			if recent[day] {
				kept[day] = figures
			}
		}
		out[byDay], _ = json.Marshal(kept)
	}
	return out
}

// reportLimit is cistore's 8 KB with room for what it may add.
const reportLimit = 8000

// fitted is build(sessions, partial, recent) for the sessions with use today or yesterday (UTC), as one line within
// reportLimit bytes: over it, the one with the oldest last message is left out, again and again, and partial says when
// one left out had use today.
func fitted(entries []entry, now time.Time, build func(kept []entry, partial bool, recent map[string]bool) any) (string, error) {
	today := now.UTC().Truncate(24 * time.Hour)
	days := []time.Time{today, today.AddDate(0, 0, -1)}
	recent := map[string]bool{}
	var kept []entry
	for _, day := range days {
		recent[day.Format(time.DateOnly)] = true
	}
	for _, e := range entries {
		if usesDay(e, days[0]) || usesDay(e, days[1]) {
			kept = append(kept, e)
		}
	}
	lastOf := func(e entry) float64 {
		if last := e.number("last"); last != nil {
			return *last
		}
		return 0
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if a, b := lastOf(kept[i]), lastOf(kept[j]); a != b {
			return a < b
		}
		return kept[i].text("id") < kept[j].text("id")
	})
	partial := false
	for {
		line, err := encodeLine(build(kept, partial, recent))
		if err != nil {
			return "", err
		}
		if len(line) <= reportLimit || len(kept) == 0 {
			return line, nil
		}
		partial = partial || usesDay(kept[0], days[0])
		kept = kept[1:]
	}
}

func shownAll(kept []entry, recent map[string]bool, totals, byDay string) []map[string]json.RawMessage {
	out := make([]map[string]json.RawMessage, 0, len(kept))
	for _, e := range kept {
		out = append(out, shown(e, recent, totals, byDay))
	}
	return out
}

// stateReport is the pods' version-1 body under the kind `account` (never `dev`: serve would take the job for a pod's
// and store no usage for it), with no status.model: no reader takes it for a pod's.
func stateReport(entries []entry, state string, every time.Duration, now time.Time) (string, error) {
	return fitted(entries, now, func(kept []entry, partial bool, recent map[string]bool) any {
		return map[string]any{"v": 1, "kind": "account", "every_s": int(every.Seconds()),
			"body": map[string]any{"state": state, "idle_s": 0, "account": map[string]any{
				"now": epoch(now), "partial": partial, "sessions": shownAll(kept, recent, "providers", "days")}}}
	})
}

// usageReport is the sessions' tokens and dollars by model; final marks the last one, on which serve stores the job's
// usage once.
func usageReport(entries []entry, final bool, now time.Time) (string, error) {
	return fitted(entries, now, func(kept []entry, partial bool, recent map[string]bool) any {
		body := map[string]any{"v": 1, "kind": "usage", "now": epoch(now), "partial": partial, "sessions": shownAll(kept, recent, "models", "model_days")}
		if final {
			body["final"] = true
		}
		return body
	})
}

func epoch(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }
