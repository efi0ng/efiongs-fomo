package schedule

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Folders below a project's place in the log store. Other readers read them: the names and fields do not change.
const (
	recordsFolder = "sweeps"     // sweeps/<name>/<run id>.json: one record for each attempt
	claimsFolder  = "sweep-days" // sweep-days/<name>/<day>.json: the day's claim
)

// Results of a run the scheduler writes itself (read by `ci-box status` too); a sweep's own words are the others.
const (
	ResultRunning = "running"
	ResultLost    = "lost" // the job service has no record of the job: nothing is known of what ran
	ResultRefused = "refused"
	resultFailed  = "failed"
	resultOK      = "ok"
)

// Record is one attempt's document: the fields every attempt has, then the extras a run adds (job, reason, job_state).
type Record map[string]any

// firstKeys are written first, in the order the Python wrote them (a record's, then a day's claim: sweep, day, at); the other
// keys follow in name order.
var firstKeys = []string{"sweep", "run_id", "started", "ended", "result", "cost_usd", "link", "ref", "period_days", "day", "at"}

func (r Record) Str(key string) string {
	s, _ := r[key].(string)
	return s
}

func (r Record) with(more map[string]any) Record {
	maps.Copy(r, more)
	return r
}

// text is the record as stored: keys in a fixed order, indented by two spaces, one newline at the end.
func (r Record) text() string {
	keys := slices.Clone(firstKeys)
	var rest []string
	for k := range r {
		if !slices.Contains(firstKeys, k) {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	var b bytes.Buffer
	b.WriteString("{")
	first := true
	for _, k := range append(keys, rest...) {
		v, ok := r[k]
		if !ok {
			continue
		}
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString("\n  ")
		b.WriteString(quoted(k))
		b.WriteString(": ")
		var value bytes.Buffer
		enc := json.NewEncoder(&value)
		enc.SetEscapeHTML(false)
		enc.SetIndent("  ", "  ")
		if enc.Encode(v) != nil {
			value.Reset()
			value.WriteString("null\n")
		}
		b.Write(bytes.TrimRight(value.Bytes(), "\n"))
	}
	if !first {
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func quoted(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}

// stamp is a time as the records say it: UTC, with a fraction only when there is one.
// Stamp is a time as the records say it.
func Stamp(t time.Time) string { return stamp(t) }

func stamp(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05-07:00")
	}
	return t.Format("2006-01-02T15:04:05.000000-07:00")
}

func runID(t time.Time) string { return t.UTC().Format("20060102-150405") }

func dayOf(t time.Time) string { return t.UTC().Format("2006-01-02") }

// StartedDay is the UTC day a record says its attempt started; ok is false when it does not say.
func StartedDay(r Record) (time.Time, bool) {
	s := r.Str("started")
	if len(s) < 10 {
		return time.Time{}, false
	}
	d, err := time.Parse("2006-01-02", s[:10])
	return d, err == nil
}

// EndedDay is the UTC day a record says its attempt ended; ok is false when it does not say.
func EndedDay(r Record) (time.Time, bool) {
	s := r.Str("ended")
	if len(s) < 10 {
		return time.Time{}, false
	}
	d, err := time.Parse("2006-01-02", s[:10])
	return d, err == nil
}

// Counts says whether a record uses up its sweep's period: a lost or refused one leaves it free.
func Counts(r Record) bool {
	res := r.Str("result")
	return res != ResultLost && res != ResultRefused
}

// NewRecord is an attempt's document: the fields every attempt has (task is the schedule's, "" for a plain one), then the extras a run adds.
func NewRecord(name, task string, days int, started time.Time, ended *time.Time, result string, extra map[string]any) Record {
	r := Record{"sweep": name, "run_id": runID(started), "started": stamp(started), "ended": nil, "result": result,
		"cost_usd": nil, "link": nil, "ref": nil, "period_days": days}
	if task != "" { // the monitor finds the map caretaker's records by this, never by the project's own schedule name
		r["task"] = task
	}
	if ended != nil {
		r["ended"] = stamp(*ended)
	}
	for k, v := range extra {
		r[k] = v
	}
	return r
}

// SyncRecords fills folder with the schedule's records from the log store, for ReadRecords; the call is made under the
// daemon's limit.
func SyncRecords(ctx context.Context, store Store, prefix, folder, name string) error {
	_, err := Within(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, store.Sync(ctx, path.Join(prefix, recordsFolder, name), filepath.Join(folder, recordsFolder, name), "*.json")
	})
	return err
}

// PutRecord writes an attempt's record, under the daemon's limit.
func PutRecord(ctx context.Context, store Store, prefix, name string, r Record) error {
	_, err := Within(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, store.Put(ctx, recordKey(prefix, name, r.Str("run_id")), r.text())
	})
	return err
}

// RunID is the run id of an attempt that started at t.
func RunID(t time.Time) string { return runID(t) }

func recordKey(prefix, name, id string) string {
	return path.Join(prefix, recordsFolder, name, id+".json")
}

// ReadRecords are the sweep's records, newest first, read from the folder a sync of its place filled (an unreadable file
// is left out). At most limit when it is above 0.
func ReadRecords(folder, name string, limit int) []Record {
	names, _ := filepath.Glob(filepath.Join(folder, recordsFolder, name, "*.json"))
	slices.Sort(names)
	slices.Reverse(names)
	var found []Record
	for _, file := range names {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) != nil || r == nil {
			continue
		}
		found = append(found, r)
		if limit > 0 && len(found) == limit {
			break
		}
	}
	return found
}

func describe(r Record) string {
	if r == nil {
		return "never"
	}
	return fmt.Sprintf("%s on %s", strings.TrimSpace(r.Str("result")), r.Str("started")[:min(10, len(r.Str("started")))])
}
