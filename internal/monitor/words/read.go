package words

import (
	"fmt"
	"math"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// Reading is what one source gave, typed: not asked yet (Pending), could not tell (CantTell, with its plain Why, which may be
// empty), or a value.
type Reading[T any] struct {
	Label    string
	Pending  bool
	CantTell bool
	Absent   bool // this machine has nothing of it: it reads as nothing there (V is zero) and shows no line of its own
	Why      string
	V        T
}

// OK is a reading that has a value; an absent one has the zero value: no daemon up, no slot up, nothing in the buckets.
func (r Reading[T]) OK() bool { return !r.Pending && !r.CantTell }

func read[T any](known map[string]sources.Result, name string) Reading[T] {
	res, ok := known[name]
	if !ok {
		return Reading[T]{Pending: true}
	}
	out := Reading[T]{Label: res.Label, Pending: res.Pending, CantTell: res.CantTell, Absent: res.Absent, Why: res.Why}
	if res.OK() {
		if v, ok := sources.Value[T](res); ok {
			out.V = v
		} else {
			out.CantTell = true
		}
	}
	return out
}

// kept is what a source that could not tell still knew (Result.Kept), zero when it knew nothing.
func kept[T any](known map[string]sources.Result, name string) T {
	v, _ := known[name].Kept.(T)
	return v
}

// Setup is what the window knows besides the readings: the projects it lists, whose each pod is, what this computer offers and the
// versions of the Factory on it.
type Setup struct {
	Names      sources.PodNames // whose a rented machine or a pool pod is, by the beginning of its name
	Projects   []string         // the listed projects, in the order of the settings
	BoxProject string           // the listed project that serves the box file's Droplet, for a merge row's likely project; "" when the Droplet is not the box file's
	// CentralBox is the Droplet's name where this computer's box file is its own, and ProductBoxes that file's product boxes: every box's
	// health then comes with the pods' reports.
	CentralBox   string
	ProductBoxes []string
	BoxOf        map[string]string    // the product box of each repository (owner/name, lower case), as the box file gives it
	ReadOnly     bool                 // this computer offers no button (the commands behind them do not run here)
	Runs         func(id string) bool // which buttons this computer can run (nil: all); the Droplet's need the launcher, and on a Mac a project's too
	Factory      Factory
	// Refused is a window whose settings file was refused: it has no reading and no project, so no project command can run in it and nothing is
	// running that it could miss (only the update, which it starts itself).
	Refused bool
}

// Inputs are the readings the header and Now need, by source. Readings made for each project are one reading of all of them: it cannot
// tell when any cannot, and holds the value of each one that could.
type Inputs struct {
	Droplet      Reading[sources.Droplet]
	DropletMerge Reading[sources.DropletMerge]
	DropletTools Reading[sources.DropletTools]
	Activity     Reading[sources.Activity]
	Spend        Reading[sources.SpendToday] // one total for every project
	Merged       Reading[[]sources.MergedPullRequests]
	Sweeps       Reading[[]sources.Sweeps]
	PodRecords   Reading[sources.PodRecords] // one for every product: absent on a computer with no box file
	Pulls        Reading[[]sources.PullRequests]
	Releases     Reading[[]sources.Releases]
	RunPod       Reading[sources.Machines]
	VastAI       Reading[sources.Machines]
	BalanceRP    Reading[sources.Balance]
	BalanceVast  Reading[sources.Balance]
	Pool         Reading[sources.Pool]
	PoolKept     sources.Pool // what the pool source still remembered when it could not tell: its ended uses, no pods
	Reports      Reading[sources.Reports]
	ReportsKept  sources.Reports // what the reports source still held when it could not tell: the boxes' readings, no pods
	Products     []productBox
	Account      Reading[sources.Account]
	AccountKept  sources.Account // what the account source still remembered when it could not tell
	Setup
	Now       time.Time     // set by Decide: the wall clock the readings' ages are told in
	WindowAge time.Duration // set by Decide: how long this window has been up
}

// InputsOf sorts the scheduler's readings into Inputs; a source that is not among them reads as not asked yet.
func InputsOf(results []sources.Result, setup Setup) Inputs {
	known := map[string]sources.Result{}
	for _, r := range results {
		known[r.Name] = r
	}
	in := Inputs{
		Droplet: readBox[sources.Droplet](known, "droplet"), DropletMerge: readBox[sources.DropletMerge](known, "droplet_merge"),
		DropletTools: readBox[sources.DropletTools](known, "droplet_tools"),
		Activity:     read[sources.Activity](known, "activity"),
		Spend:        oneSpend(readEach[sources.SpendToday](known, "spend", setup.Projects)),
		Merged:       readEach[sources.MergedPullRequests](known, "merged", setup.Projects), Sweeps: readEach[sources.Sweeps](known, "sweeps", setup.Projects),
		PodRecords: readBox[sources.PodRecords](known, "pod_records"), Pulls: readEach[sources.PullRequests](known, "pulls", setup.Projects),
		Releases: readEach[sources.Releases](known, "release", setup.Projects),
		RunPod:   read[sources.Machines](known, "machines_runpod"), VastAI: read[sources.Machines](known, "machines_vastai"),
		BalanceRP: read[sources.Balance](known, "balance_runpod"), BalanceVast: read[sources.Balance](known, "balance_vastai"),
		Pool: read[sources.Pool](known, "pool"), PoolKept: kept[sources.Pool](known, "pool"), Reports: read[sources.Reports](known, "reports"),
		Account: read[sources.Account](known, "account"), AccountKept: kept[sources.Account](known, "account"), Setup: setup,
	}
	in.ReportsKept = kept[sources.Reports](known, "reports")
	// With no project read there is no spend source to say that the log store cannot be read: the pods' records say it.
	if len(setup.Projects) == 0 && in.PodRecords.CantTell {
		in.Spend = Reading[sources.SpendToday]{Label: in.Spend.Label, CantTell: true, Why: in.PodRecords.Why}
	}
	in.takeBoxes(known)
	return in
}

// readBox is a reading of a box: with no box file for it there is no source, and it is absent (nothing there to read), never "checking…"
// once the readings are in.
func readBox[T any](known map[string]sources.Result, name string) Reading[T] {
	if _, listed := known[name]; !listed && len(known) > 0 {
		return Reading[T]{Absent: true}
	}
	return read[T](known, name)
}

// readEach is the reading of every listed project's source of a kind: pending while any is not asked yet (and none cannot tell), cannot
// tell when any cannot (naming the project when more than one is listed), else a value of each project's, in the order listed.
func readEach[T any](known map[string]sources.Result, kind string, projects []string) Reading[[]T] {
	out := Reading[[]T]{V: []T{}}
	asked := false
	for _, p := range projects {
		name := sources.SourceName(kind, p)
		if _, made := known[name]; !made { // a project may have none of a kind (no log store): nothing to read for it
			continue
		}
		asked = true
		r := read[T](known, name)
		if r.Label != "" && out.Label == "" {
			out.Label = r.Label
		}
		switch {
		case r.CantTell:
			if !out.CantTell {
				out.CantTell, out.Why = true, r.Why
				if r.Why != "" && len(projects) > 1 {
					out.Why = p + ": " + r.Why
				}
			}
		case r.Pending:
			out.Pending = true
		case r.OK():
			out.V = append(out.V, r.V)
		}
	}
	out.Pending = (out.Pending || (!asked && len(known) == 0)) && !out.CantTell // nothing at all is made yet: not asked, not absent
	return out
}

// Money is an amount in dollars with the digits it is read by: cents from a dollar up, thousandths below.
func Money(amount float64) string {
	if amount >= 1 || amount == 0 {
		return fmt.Sprintf("$%.2f", amount)
	}
	return fmt.Sprintf("$%.3f", amount)
}

// Hourly is a price an hour, in one format wherever it shows: below a cent it keeps the digits that matter ($0.0021, not $0.002).
func Hourly(amount float64) string {
	if amount > 0 && amount < 0.01 {
		return fmt.Sprintf("$%.4f", amount)
	}
	return Money(amount)
}

// DurationWords is "12 min 05 s" under an hour and "1 h 30 min" from it.
func DurationWords(seconds float64) string {
	minutes := int(math.Floor(seconds / 60))
	if minutes >= 60 {
		return fmt.Sprintf("%d h %02d min", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min %02d s", minutes, int(seconds)%60)
}

// CantTell is what a line says when its source could not answer: "can't tell", and the reason when there is one in plain words.
func CantTell(why string) string {
	if why == sources.LoginRefused {
		return why
	}
	if why == "" {
		return "can't tell"
	}
	return "can't tell · " + why
}

// unread is the words of a source that has no value: "checking…" until it is asked, else it cannot tell.
func unread[T any](r Reading[T]) string {
	if r.Pending {
		return "checking…"
	}
	return CantTell(r.Why)
}

func roundEven(x float64) float64 { return math.RoundToEven(x) }

// Row is one line of a group: a dot, a name, what it says and its figure (cost, size, time).
type Row struct {
	Dot    string      `json:"dot"` // up, busy, down, unknown, bad or none
	Name   string      `json:"name"`
	Sub    string      `json:"sub"`
	Figure string      `json:"figure"`
	Hover  string      `json:"hover,omitempty"`
	URL    string      `json:"url,omitempty"`    // a catalog page the line opens in the browser
	Memory *MemoryView `json:"memory,omitempty"` // a box's memory under its line (the Now tab's Droplet and product box lines)
	Action *Action     `json:"action,omitempty"` // a product box's one button (the Merges tab's rows)
}
