package suite

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
)

// Task is one project's scheduled full suite. Make it with New; it is the Task of one schedule of its scheduler.
type Task struct {
	Store   schedule.Store
	Source  Source
	Tracker Tracker
	Prefix  string // the project's place in the log store: "." is its root
	Folder  string // where scheduled/ is synced to
	Answer  string // the folder `landing suite` leaves job.json in
	Target  string // the branch the suite tests: the target of a record that names none
	Hour    int    // the UTC hour from which the day's run may start
	Team    string // the tracker's team key: a landed plan named <team>-<n> is related to the issue
	Now     func() time.Time
	Say     func(string)

	found      []*verdict // the verdicts read this pass; nil when none was read
	readNow    bool       // a read was made this pass: only then may a run start
	head       string     // the target's head Due found worth a run
	loaded     bool       // the log store was read in this process: a restart reads it first, so an unfiled red is filed again
	settledDay string     // the day whose attempt is known (started, or found on the log store): nothing more today
	checked    time.Time  // when a day without an attempt last found the target unmoved
	unfiled    []*verdict // the red runs read or made here whose filing is not recorded, newest first
	receipts   map[string]*filing
	filed      map[string]bool // run ids whose filing and record are both on the log store: a job read after a restart is not filed again
}

var _ schedule.Task = (*Task)(nil)

// New is the task with its seams; set the fields it leaves out (Hour, Team, Target) before the first pass.
func New(store schedule.Store, source Source, tracker Tracker, prefix, folder, answer string) *Task {
	return &Task{Store: store, Source: source, Tracker: tracker, Prefix: prefix, Folder: folder, Answer: answer, Now: time.Now,
		Say: func(string) {}, receipts: map[string]*filing{}, filed: map[string]bool{}}
}

func (t *Task) key(parts ...string) string { return path.Join(append([]string{t.Prefix}, parts...)...) }

func (t *Task) put(ctx context.Context, key, text string) error {
	_, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, t.Store.Put(ctx, key, text) })
	return err
}

// Look reads the log store when it is time to (Due uses what is read) and files each red not yet filed. A lasting
// failure of the tracker is its own, said each pass, and never decides whether the day's run is due.
func (t *Task) Look(ctx context.Context, now time.Time) string {
	now = now.UTC()
	t.found, t.readNow = nil, false
	found, read, err := t.read(ctx, now)
	if err != nil { // the log store did not answer: no run this pass, but the filing is still tried
		t.Say("the scheduled suite's records could not be read: " + err.Error())
	} else {
		t.found, t.readNow = found, read
	}
	var lines []string
	for _, red := range slices.Clone(t.unfiled) {
		lines = append(lines, t.file(ctx, red))
	}
	return strings.Join(lines, "; ")
}

func (t *Task) read(ctx context.Context, now time.Time) (found []*verdict, read bool, err error) {
	day := dayOf(now)
	if t.loaded && (now.Hour() < t.Hour || t.settledDay == day || (!t.checked.IsZero() && now.Sub(t.checked) < recheck)) {
		return nil, false, nil
	}
	// an old copy may lack another host's attempt: it must not decide that a day has none
	if _, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, t.Store.Sync(ctx, t.key(scheduledFolder), filepath.Join(t.Folder, scheduledFolder), only)
	}); err != nil {
		return nil, false, err
	}
	found, older := t.copy().scanned(t.Target)
	t.loaded = true
	pending := map[string]*verdict{} // what is pending here is never dropped by a read: its record may not be on the log store yet
	for _, v := range t.unfiled {
		pending[v.runID] = v
	}
	for _, v := range append(slices.Clone(found), older...) {
		switch {
		case v.red() && v.filed():
			delete(pending, v.runID)
			t.filed[v.runID] = true // its receipt is on the log store: a job of it settled after a restart is not filed again
		case v.red() && !t.filed[v.runID]:
			if _, has := pending[v.runID]; !has {
				pending[v.runID] = v // filed again from the record, not run again
			}
		}
	}
	t.unfiled = t.unfiled[:0]
	for _, v := range pending {
		t.unfiled = append(t.unfiled, v)
	}
	slices.SortFunc(t.unfiled, func(a, b *verdict) int { return strings.Compare(b.runID, a.runID) })
	return found, true, nil
}

func (t *Task) copy() copyOf { return copyOf(t.Folder) }

func dayOf(now time.Time) string { return now.UTC().Format(time.DateOnly) }

// Due says whether the target moved since the last verdict, from the hour of a day with no attempt. A look that finds
// the target unmoved leaves the day open, so a landing later that day still gets its run.
func (t *Task) Due(ctx context.Context, now time.Time) bool {
	now = now.UTC()
	day := dayOf(now)
	if !t.readNow || now.Hour() < t.Hour || t.settledDay == day {
		return false
	}
	head, err := schedule.Within(ctx, t.Source.Head)
	if err != nil {
		t.Say("the target's head could not be read, so there is no scheduled run this pass: " + err.Error())
		return false
	}
	t.head = head
	if t.copy().attempted(day) {
		t.settledDay = day
		return false
	}
	if len(t.found) > 0 && t.found[0].head == head {
		t.checked = now
		return false
	}
	return true
}

// Claim is the day's attempt, where the time gate and the spend total read it.
func (t *Task) Claim(now time.Time) (key, text string) {
	now = now.UTC()
	data, _ := json.MarshalIndent(struct {
		Day  string `json:"day"`
		Head string `json:"head"`
		At   string `json:"at"`
	}{dayOf(now), t.head, schedule.Stamp(now)}, "", "  ")
	return path.Join(scheduledFolder, attemptsFolder, dayOf(now)+".json"), string(data) + "\n"
}

// Begun uses the day up whatever the run's outcome: one attempt a day.
func (t *Task) Begun(now time.Time) { t.settledDay = dayOf(now) }

// answer is what `landing suite` leaves in its folder: when it started, then the head and the result, or the reason
// nothing ran.
type answer struct {
	Started    string            `json:"started"`
	Head       string            `json:"head"`
	Result     *landing.Document `json:"result"`
	NotStarted *string           `json:"not_started"`
}

// madeBy says whether the answer was written by the job and not left by an earlier run: it started after the service
// started the job.
func (a answer) madeBy(job daemon.Job) bool {
	started, err := time.Parse(time.RFC3339Nano, a.Started)
	return err == nil && !job.Started.IsZero() && !started.Before(job.Started)
}

func (t *Task) readAnswer() (answer, bool) {
	var a answer
	data, err := os.ReadFile(filepath.Join(t.Answer, "job.json"))
	return a, err == nil && json.Unmarshal(data, &a) == nil
}

// stopped is the document of a run that has no result of its own.
func (t *Task) stopped(outcome, message string) landing.Document {
	d := landing.NewDocument("", "", t.Target, false, false, false, "")
	d.Finish(outcome, message)
	return d
}

// Finish is the ended job's outcome, from the folder it left: the landing job's result. A job that left none, or one
// an earlier run left, is a run with no verdict.
func (t *Task) Finish(ctx context.Context, job daemon.Job, _ time.Time) (schedule.Outcome, error) {
	done, ok := t.readAnswer()
	var result landing.Document
	switch {
	case !ok || !done.madeBy(job):
		code := "unknown"
		if job.ExitCode != nil {
			code = fmt.Sprint(*job.ExitCode)
		}
		result = t.stopped("unknown", fmt.Sprintf("the landing job ended (exit status %s) without a result, so what happened is unknown: the branch may have been landed; "+
			"check the daemon's log, ci-logs and git log origin/%s before approving again", code, t.Target))
	case done.NotStarted != nil:
		result = t.stopped("stopped", *done.NotStarted)
	case done.Result == nil:
		return schedule.Outcome{}, fmt.Errorf("the job's answer holds no result")
	default:
		result = *done.Result
	}
	head := done.Head
	if head == "" {
		head = deref(result.BranchHead)
	}
	return t.outcome(ctx, result, head), nil
}

// words is the record's word for an outcome: green and red for a verdict, else the outcome's own.
func words(outcome string) string {
	switch outcome {
	case "verified":
		return "green"
	case red:
		return "red"
	case "":
		return "stopped"
	}
	return outcome
}

func (t *Task) outcome(ctx context.Context, result landing.Document, head string) schedule.Outcome {
	cost := 0.0
	var record any
	if result.CostUSD != nil {
		cost, record = float64(*result.CostUSD), *result.CostUSD
	}
	line := fmt.Sprintf("scheduled full run at %s: %s, $%.3f", head[:min(7, len(head))], result.Outcome, cost)
	out := schedule.Outcome{Result: words(result.Outcome), Cost: record, Ref: deref(result.RunID)}
	found := verdictOf(result, nil, t.Target)
	switch {
	case found != nil && found.red() && (t.filed[found.runID] || t.isUnfiled(found.runID)):
		// a restart read the red from the log store before this job was settled
		state := "being tried"
		if t.filed[found.runID] {
			state = "done"
		}
		line += "; its filing is already " + state
	case found != nil && found.red():
		found.recorded = false // the job's own save of its record may have failed: the filing step writes it again
		t.unfiled = append(t.unfiled, found)
		line += "; " + t.file(ctx, found)
	case found == nil && slices.Contains(verdicts, result.Outcome):
		line += "; no readable result, so no verdict: today's attempt is used and the next day tries again"
	case found != nil && found.outcome != "verified":
		line += "; recorded, not filed"
	}
	out.Line = line
	return out
}

func (t *Task) isUnfiled(runID string) bool {
	return slices.ContainsFunc(t.unfiled, func(v *verdict) bool { return v.runID == runID })
}
