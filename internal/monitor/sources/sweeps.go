package sources

import (
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

const (
	scheduledScan = 30          // the newest of the scheduler's own records read
	sweepsScan    = 30          // the newest sweep records read
	auditSweep    = "map-audit" // the one sweep whose cost joins the day's spend: the full suite's is in its job record under scheduled/
	auditScan     = 3           // an audit runs at most once a day
)

var sweepID = regexp.MustCompile(`^\d{8}-\d{6}$`)

// SweepRecord is one attempt of a sweep of the daemon's broker, as it writes it to ci-logs sweeps/<name>/<run id>.json. Cards and
// PR are what the map audit adds: its row reads the number of cards and the pull request (PR, else the number at the end of the
// pull request's Link). Reason is why a refused sweep could not start.
type SweepRecord struct {
	Sweep   string   `json:"sweep"`
	RunID   string   `json:"run_id"`
	Started string   `json:"started"`
	Ended   string   `json:"ended"` // null while it runs
	Result  string   `json:"result"`
	CostUSD *float64 `json:"cost_usd"`
	Link    string   `json:"link"`
	Cards   []string `json:"cards"`
	PR      int      `json:"pr"`
	Reason  string   `json:"reason"`
	// What the map audit adds (cost_usd is its pod and its model together): the model's own dollars, the harness and the model.
	// Absent in an older record, and in a run that rented nothing.
	ModelUSD *float64 `json:"model_usd"`
	Harness  string   `json:"harness"`
	Model    string   `json:"model"`
}

// Seconds is the sweep's running time, from started to ended; nil while it runs or when either cannot be read.
func (r SweepRecord) Seconds() *float64 {
	start, okStart := utcInstant(r.Started)
	end, okEnd := utcInstant(r.Ended)
	if !okStart || !okEnd || end.Before(start) {
		return nil
	}
	seconds := end.Sub(start).Seconds()
	return &seconds
}

// Sweeps are one project's newest sweep records, newest first.
type Sweeps struct {
	Project string
	Records []SweepRecord
}

// readSweeps reads the newest scan records under prefix (sweeps/ or sweeps/<name>/), newest first by run id (the UTC start). A folder
// that cannot be listed is an error; a record that cannot be read or understood is left out.
func readSweeps(store Store, prefix string, scan int) ([]SweepRecord, error) {
	read := ReadStore(store)
	code, out := read("list", ciLogsPrefix+prefix)
	if code != 0 {
		return nil, errors.New("the sweeps folder can't be read")
	}
	type key struct{ name, id string }
	var keys []key
	for _, line := range strings.Split(out, "\n") {
		k, _, _ := strings.Cut(line, "\t")
		id := strings.TrimSuffix(path.Base(k), ".json")
		if id != path.Base(k) && sweepID.MatchString(id) {
			keys = append(keys, key{path.Base(path.Dir(k)), id})
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].id > keys[j].id })
	records := []SweepRecord{}
	for _, k := range keys {
		code, text := read("get", ciLogsPrefix+"sweeps/"+k.name+"/"+k.id+".json")
		var r SweepRecord
		if code != 0 || json.Unmarshal([]byte(text), &r) != nil || r.Sweep == "" {
			continue
		}
		if records = append(records, r); len(records) == scan {
			break
		}
	}
	return records, nil
}

// SweepsSource reads the newest 30 sweep records, beside ScheduledRecords. A folder it cannot read is "can't tell".
func SweepsSource(project string, store Store) Source {
	return Named{N: SourceName("sweeps", project), L: "Sweeps", Do: func() (any, error) {
		records, err := readSweeps(store, "sweeps/", sweepsScan)
		return Sweeps{project, records}, err
	}}
}

// AuditPod is whether the record is of a map audit that rented a pod (a refused one rented none, and a known cost of zero is a run
// with no pod).
func (r SweepRecord) AuditPod() bool {
	return r.Sweep == auditSweep && r.Result != "refused" && (r.CostUSD == nil || *r.CostUSD > 0)
}

// SpendRecords are the records the day's spend adds up from ci-logs: the scheduled full runs' job records and the map audit's sweep
// records (as results.Records), nil when ci-logs cannot be read, so the kinds the comments give still count. An audit's cost here
// leaves out its model's: (that is in the model spend); an older record with no model cost keeps its whole cost, which cannot
// be split. The bool is whether the audits' folder was read, for the model spend's "at least".
func SpendRecords(store Store) func() ([]results.Record, bool) {
	scheduled := ScheduledRecords(store)
	return func() ([]results.Record, bool) {
		records := scheduled()
		if records == nil {
			return nil, false
		}
		swept, err := readSweeps(store, "sweeps/"+auditSweep+"/", auditScan) // an unreadable folder adds nothing
		for _, r := range swept {
			cost := 0.0
			if r.CostUSD != nil {
				cost = *r.CostUSD
				if r.ModelUSD != nil {
					cost = max(cost-*r.ModelUSD, 0)
				}
			}
			records = append(records, results.Record{StartedUTC: r.Started, RunID: r.RunID, CostUSD: cost, Scheduled: true,
				Audit: r.AuditPod(), ModelUSD: r.ModelUSD, Harness: r.Harness, Model: r.Model})
		}
		return records, err == nil
	}
}

var runID = regexp.MustCompile(`^\d{8}-\d{6}-`)

// ScheduledRecords reads the job records of the scheduled full runs from the bucket's ci-logs (scheduled/<run id>/job.json): the newest 30
// the scheduler made, hand-run trials left out before the count. It returns nil when ci-logs cannot be read, so the kinds the comments give
// still count.
func ScheduledRecords(store Store) func() []results.Record {
	return func() []results.Record {
		read := ReadStore(store)
		code, out := read("list", ciLogsPrefix+"scheduled/")
		if code != 0 {
			return nil
		}
		var ids []string
		for _, line := range strings.Split(out, "\n") {
			key, _, _ := strings.Cut(line, "\t")
			if id := path.Base(path.Dir(key)); path.Base(key) == "job.json" && runID.MatchString(id) {
				ids = append(ids, id)
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(ids)))
		records := []results.Record{}
		for _, id := range ids {
			code, text := read("get", ciLogsPrefix+"scheduled/"+id+"/job.json")
			var r results.Record
			if code != 0 || json.Unmarshal([]byte(text), &r) != nil || !r.Scheduled {
				continue
			}
			if records = append(records, r); len(records) == scheduledScan {
				break
			}
		}
		return records
	}
}
