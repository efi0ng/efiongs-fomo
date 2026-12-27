package sources

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

const (
	scheduledScan = 30 // the newest of the scheduler's own records read
	sweepsScan    = 30 // the newest sweep records read
)

// CaretakerTask is the task the Factory writes in each of the map caretaker's sweep records and names its leases by; the project
// names its schedule as it likes.
const CaretakerTask = "map-caretaker"

// formerCaretaker is what records and leases made before the rename say: the one read-only mapping, so they still show as the caretaker.
const formerCaretaker = "map-audit"

// IsCaretakerPlan is whether a lease's plan is the map caretaker's.
func IsCaretakerPlan(plan string) bool { return plan == CaretakerTask || plan == formerCaretaker }

// CaretakerOrigin is whether a lease's origin names the caretaker's run ("<plan> <run id>").
func CaretakerOrigin(origin, runID string) bool {
	return origin == CaretakerTask+" "+runID || origin == formerCaretaker+" "+runID
}

var sweepID = regexp.MustCompile(`^\d{8}-\d{6}$`)

// SweepRecord is one attempt of a sweep of the daemon's broker, as it writes it to ci-logs sweeps/<name>/<run id>.json. Cards and
// PR are what the map caretaker adds: its row reads the number of cards and the pull request (PR, else the number at the end of the
// pull request's Link). Reason is why a refused sweep could not start.
type SweepRecord struct {
	Sweep   string   `json:"sweep"`
	Task    string   `json:"task"` // the schedule's task; absent in a record made before it was written
	RunID   string   `json:"run_id"`
	Started string   `json:"started"`
	Ended   string   `json:"ended"` // null while it runs
	Result  string   `json:"result"`
	CostUSD *float64 `json:"cost_usd"`
	Link    string   `json:"link"`
	Cards   []string `json:"cards"`
	PR      int      `json:"pr"`
	Reason  string   `json:"reason"`
	// What the map caretaker adds (cost_usd is its pod and its model together): the model's own dollars, the harness and the model.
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

// readSweeps reads the newest scan records (0: no limit) at sweeps/<name>/<run id>.json, newest first by run id (the UTC start),
// counting only those keep accepts (nil: all), so records it refuses never use up the scan, and none whose run id is before since ("" for no
// limit), which are not read. A folder that cannot be listed is an error; a record that cannot be fetched or decoded is left out, and
// unread says whether there was any.
func readSweeps(store Store, scan int, since string, keep func(SweepRecord) bool) (records []SweepRecord, unread bool, err error) {
	read := ReadStore(store)
	code, out := read("list", ciLogsPrefix+"sweeps/")
	if code != 0 {
		return nil, false, errors.New("the sweeps folder can't be read")
	}
	type key struct{ name, id string }
	var keys []key
	for _, line := range strings.Split(out, "\n") {
		k, _, _ := strings.Cut(line, "\t")
		// The listing is recursive: another product's place may lie below this folder, and its records are not ours.
		rel, ours := strings.CutPrefix(k, ciLogsPrefix+"sweeps/")
		name, file, nested := strings.Cut(rel, "/")
		id, isJSON := strings.CutSuffix(file, ".json")
		if ours && nested && isJSON && sweepID.MatchString(id) {
			keys = append(keys, key{name, id})
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].id > keys[j].id })
	records = []SweepRecord{}
	for _, k := range keys {
		if k.id < since {
			break
		}
		code, text := read("get", ciLogsPrefix+"sweeps/"+k.name+"/"+k.id+".json")
		if code != 0 {
			unread = true
			continue
		}
		var r SweepRecord
		if json.Unmarshal([]byte(text), &r) != nil {
			unread = true
			continue
		}
		if r.Sweep == "" {
			continue
		}
		if keep != nil && !keep(r) {
			continue
		}
		if records = append(records, r); len(records) == scan {
			break
		}
	}
	return records, unread, nil
}

// SweepsSource reads the newest 30 sweep records, beside ScheduledRecords. A folder it cannot read is "can't tell".
func SweepsSource(project string, store Store) Source {
	return Named{N: SourceName("sweeps", project), L: "Sweeps", Do: func() (any, error) {
		records, _, err := readSweeps(store, sweepsScan, "", nil)
		return Sweeps{project, records}, err
	}}
}

// Caretaker is whether the record is the map caretaker's: its task, or, in a record made before the task was written, the sweep
// name it had then.
func (r SweepRecord) Caretaker() bool {
	return r.Task == CaretakerTask || (r.Task == "" && r.Sweep == formerCaretaker)
}

// AuditPod is whether the record is of a map caretaker pass that rented a pod (a refused one rented none, and a known cost of zero is a run
// with no pod).
func (r SweepRecord) AuditPod() bool {
	return r.Caretaker() && r.Result != "refused" && (r.CostUSD == nil || *r.CostUSD > 0)
}

// SpendRecords are the records the day's spend adds up from ci-logs: the scheduled full runs' job records and the map caretaker's sweep
// records (as results.Records) of the passes that rented a pod, so the record of a closed pull request or a refused pass is no second run.
// A caretaker pass's cost here leaves out its model's: (that is in the model spend); an older record with no model cost keeps its whole
// cost, which cannot be split. A folder that cannot be listed adds nothing and the other is still read; the records are nil when nothing
// could be read, so the kinds the comments give still count. The bool is whether both folders were listed and every record of today or
// the previous UTC day of now was fetched and decoded.
//
// It reads no sweep record that started before that previous day (the day's spend is today's; a pass begun just before midnight still counts).
func SpendRecords(store Store) func(now time.Time) ([]results.Record, bool) {
	return func(now time.Time) ([]results.Record, bool) {
		since := now.UTC().AddDate(0, 0, -1).Format("20060102")
		records, fetched := ScheduledRecords(store, since)
		// Every one since then, with no cap: a cap could stop the read before a record that cannot be read.
		swept, unread, err := readSweeps(store, 0, since, SweepRecord.AuditPod)
		for _, r := range swept {
			cost := 0.0
			if r.CostUSD != nil {
				cost = *r.CostUSD
				if r.ModelUSD != nil {
					cost = max(cost-*r.ModelUSD, 0)
				}
			}
			records = append(records, results.Record{StartedUTC: r.Started, RunID: r.RunID, CostUSD: cost, Scheduled: true,
				ModelUSD: r.ModelUSD, Harness: r.Harness, Model: r.Model})
		}
		return records, fetched && !unread && err == nil
	}
}

var runID = regexp.MustCompile(`^\d{8}-\d{6}-`)

// ScheduledRecords reads the job records of the scheduled full runs from the bucket's ci-logs (scheduled/<run id>/job.json): the newest 30
// the scheduler made, hand-run trials left out before the count. It returns nil when ci-logs cannot be listed, so the kinds the comments
// give still count. fetched is false then, and when a record whose run id is dated since (YYYYMMDD) or later could not be fetched or
// decoded; an older one is not today's.
func ScheduledRecords(store Store, since string) (records []results.Record, fetched bool) {
	read := ReadStore(store)
	code, out := read("list", ciLogsPrefix+"scheduled/")
	if code != 0 {
		return nil, false
	}
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		listed, _, _ := strings.Cut(line, "\t")
		rel, ours := strings.CutPrefix(listed, ciLogsPrefix+"scheduled/")
		if id, file, _ := strings.Cut(rel, "/"); ours && file == "job.json" && runID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	records, fetched = []results.Record{}, true
	for _, id := range ids {
		code, text := read("get", ciLogsPrefix+"scheduled/"+id+"/job.json")
		if code != 0 {
			fetched = fetched && id < since
			continue
		}
		var r results.Record
		if json.Unmarshal([]byte(text), &r) != nil {
			fetched = fetched && id < since
			continue
		}
		if !r.Scheduled {
			continue
		}
		if records = append(records, r); len(records) == scheduledScan {
			break
		}
	}
	return records, fetched
}
