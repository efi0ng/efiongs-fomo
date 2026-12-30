// Package audit is the Task of the map caretaker's schedule: one card a day, its job started with the run's id and the card,
// its result read from the folder the job leaves. It keeps the audit honest on its own, with no owner in the loop: two
// paid failures in a row file one issue and stop it until the issue closes, a day count with no audit that ended ok files
// another, a pull request that cannot land is closed and replaced, and a card with an open issue of the audit is skipped.
// While its project's product box does not answer it starts, closes and files nothing.
// It reads GitHub and the tracker at most every ten minutes and the log store when its records changed.
package audit

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

// Recheck is how often GitHub, the tracker and the records are read again.
const Recheck = 10 * time.Minute

// scan is how many of the schedule's newest records are read at least; recordsADay is the most a UTC day adds (a run and its
// conflict close for the scheduled pass and each rerun, a refusal and a stop), so that the days of NoOKDays are all read.
const (
	scan        = 60
	recordsADay = 2*(RerunsADay+1) + 2
)

// githubConflict is the reason said for a pull request GitHub marks unmergeable.
const githubConflict = "GitHub cannot merge it (a conflict)"

// FailedInARow is the paid failures in a row that stop the audit.
const FailedInARow = 2

// Task is the map caretaker's task. Make it with New.
type Task struct {
	Name     string // the schedule's name: its records are sweeps/<Name>
	Days     int    // the schedule's period, as its records say it
	Store    schedule.Store
	Prefix   string // the project's place in the log store
	Folder   string // where the records are synced to
	Answer   string // the folder the audit's job leaves job.json in
	Forge    Forge
	Cards    Cards
	Tracker  suite.Tracker // files into the project's team with its labels and priority; no assignee
	NoOKDays int           // the days with no audit that ended ok after which an issue is filed
	Say      func(string)
	// Suffix ends the title of every issue of this audit, so that several audits may file into one team: only titles with
	// it stop this one or skip its cards. Empty for a landing project.
	Suffix string
	// Unavailable says why the project's product box cannot be used, "" when it answers; nil for a repository with no box.
	// Meanwhile no audit starts, and Look closes and files nothing.
	Unavailable func() string

	mu      sync.Mutex
	reports map[int]report // pull request -> why the merge side says it cannot land

	history    []schedule.Record // the schedule's records, newest first
	loaded     bool              // history was read
	dirty      bool              // a run began or ended since: read the records again
	recordsAt  time.Time
	remoteAt   time.Time // when GitHub and the tracker were last asked, whatever came of it
	remoteOK   bool      // the last ask of both answered
	pullsOK    bool      // the last ask of GitHub answered
	trackerOK  bool      // the last ask of the tracker answered
	pulls      []Pull    // the audit's open pull requests as last read
	issues     []suite.Issue
	card       string // the card chosen for the next run; "" when none
	cardAt     time.Time
	cardKey    string // the skip list the card was chosen under
	told       map[string]bool
	asked      bool // GitHub and the tracker were asked at least once
	issuesRead bool
	firstLook  time.Time // the first look at an empty history
	rerun      *dropped  // the rerun the last Rerun found due, for Arguments
}

var (
	_ schedule.Task     = (*Task)(nil)
	_ schedule.Starter  = (*Task)(nil)
	_ schedule.Rerunner = (*Task)(nil)
	_ schedule.Blocker  = (*Task)(nil)
)

// New is the task of the schedule name, with its seams; set NoOKDays and Say before the first pass.
func New(name string, days int, store schedule.Store, prefix, folder, answer string, forge Forge, cards Cards, tracker suite.Tracker) *Task {
	return &Task{Name: name, Days: days, Store: store, Prefix: prefix, Folder: folder, Answer: answer, Forge: forge, Cards: cards, Tracker: tracker,
		Say: func(string) {}, reports: map[int]report{}, told: map[string]bool{}}
}

// CannotLand is what the merge side tells the task when an audit's pull request cannot land (red tests, a broken limit, a
// refused merge): the task closes it with a comment, deletes its branch, counts a failure and lets the next audit replace it.
// A pull request the owner asked changes on is left alone. Safe to call from another goroutine.
// The reason is of the head it names: once the pull request is pushed again, it is no reason. An empty reason takes back
// one reported before and not yet acted on.
func (t *Task) CannotLand(number int, head, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if why == "" {
		delete(t.reports, number)
		return
	}
	t.reports[number] = report{head, why}
}

// report is the merge side's reason a pull request's head cannot land.
type report struct{ head, why string }

func (t *Task) tell(text string) {
	if !t.told[text] {
		t.told[text] = true
		t.Say(text)
	}
}

// Look is called every pass: it reads what changed and acts on it. A line, or "".
func (t *Task) Look(ctx context.Context, now time.Time) string {
	if t.Days <= 0 { // a schedule of no days is off: it starts nothing, and closes and files nothing either
		return ""
	}
	now = now.UTC()
	changed := !t.loaded || t.dirty // a run began or ended: what its record says is acted on now, not at the next read
	if changed || now.Sub(t.recordsAt) >= Recheck {
		t.load(ctx, now)
	}
	refreshed := !t.asked || now.Sub(t.remoteAt) >= Recheck
	if refreshed {
		t.asked, t.remoteAt = true, now
		t.remote(ctx)
	}
	if !t.loaded || !refreshed && !changed || t.boxSilent() != "" {
		return ""
	}
	var lines []string
	add := func(line string) {
		if line != "" {
			lines = append(lines, line)
		}
	}
	if t.pullsOK {
		add(t.replace(ctx, now))
	}
	if t.trackerOK { // the inactivity issue is the safety net for a broken audit: it needs the tracker, not GitHub
		add(t.stop(ctx, now))
		add(t.noGood(ctx, now))
	}
	return strings.Join(lines, "; ")
}

func (t *Task) load(ctx context.Context, now time.Time) {
	t.recordsAt = now
	if err := schedule.SyncRecords(ctx, t.Store, t.Prefix, t.Folder, t.Name); err != nil {
		t.tell(fmt.Sprintf("%s: its records could not be read, so no audit starts: %v", t.Name, err))
		t.loaded = false
		return
	}
	t.history, t.loaded, t.dirty = schedule.ReadRecords(t.Folder, t.Name, max(scan, (t.NoOKDays+1)*recordsADay)), true, false
}

// remote reads the open audit pull requests and the tracker's open issues; both must answer or nothing starts, but each
// one that answers is acted on without the other.
func (t *Task) remote(ctx context.Context) {
	t.pullsOK, t.trackerOK = false, false
	pulls, err := schedule.Within(ctx, t.Forge.Pulls)
	if err != nil {
		t.Say(fmt.Sprintf("%s: the open pull requests could not be read, so no audit starts: %v", t.Name, err))
	} else {
		t.pulls, t.pullsOK = pulls, true
	}
	issues, err := schedule.Within(ctx, t.Tracker.Open)
	if err != nil {
		t.Say(fmt.Sprintf("%s: the open issues could not be read, so no audit starts: %v", t.Name, err))
	} else {
		t.issues, t.issuesRead, t.trackerOK = issues, true, true
	}
	t.remoteOK = t.pullsOK && t.trackerOK
	if !t.pullsOK {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for number := range t.reports { // a report of a pull request that is no longer open has nothing left to do
		if !slices.ContainsFunc(pulls, func(p Pull) bool { return p.Number == number }) {
			delete(t.reports, number)
		}
	}
}

func (t *Task) boxSilent() string {
	if t.Unavailable == nil {
		return ""
	}
	return t.Unavailable()
}

// Blocked holds a due audit while the project's product box does not answer: no day is claimed.
func (t *Task) Blocked(context.Context, time.Time) string { return t.boxSilent() }

// write adds a record of the task's own to the schedule's records, its run id a second later when that one is taken.
func (t *Task) write(ctx context.Context, now time.Time, result string, extra map[string]any) error {
	at := now
	for slices.ContainsFunc(t.history, func(r schedule.Record) bool { return r.Str("run_id") == schedule.RunID(at) }) {
		at = at.Add(time.Second)
	}
	r := schedule.NewRecord(t.Name, daemon.TaskAudit, t.Days, at, &at, result, extra)
	if err := schedule.PutRecord(ctx, t.Store, t.Prefix, t.Name, r); err != nil {
		return err
	}
	t.history = slices.Insert(t.history, 0, r)
	return nil
}

// replace closes each audit pull request that cannot land and counts it as a failed run, and one whose run's result never
// reached the schedule (see orphan). One the owner asked changes on waits; an orphan the owner approved waits too.
func (t *Task) replace(ctx context.Context, now time.Time) string {
	var lines []string
	for _, p := range slices.Clone(t.pulls) {
		t.mu.Lock()
		got, reported := t.reports[p.Number]
		t.mu.Unlock()
		why := got.why
		reported = reported && got.head == p.Head
		unmergeable := p.Mergeable != nil && !*p.Mergeable // GitHub's verdict outranks an older report of red tests
		orphaned := false
		switch {
		case p.ChangesRequested:
			continue
		case unmergeable:
			why = githubConflict
		case reported:
		case t.conflictRecorded(p): // its close failed, and a restart lost the report and GitHub has no verdict yet
			why = queue.ConflictReason
		case t.orphan(p, now):
			why, orphaned = "its run's result never reached the schedule", true
		default:
			continue
		}
		if (why == githubConflict || why == queue.ConflictReason) && t.awaitsResult(p) {
			continue // the card is known once the run's result is settled: a conflict recorded now would lose it
		}
		fresh, found := t.current(ctx, p)
		if !found || orphaned && fresh.Approved || reported && fresh.EverAsked && daemon.AgeReason(why) || unmergeable && (fresh.Mergeable == nil || *fresh.Mergeable) { // pushed to, changed on or mergeable since it was read
			continue
		}
		p = fresh
		result, comment := resultFailed, "Replaced by the next audit: it could not land ("+why+")."
		extra := map[string]any{"cost_usd": 0.0, "ref": p.Branch, "branch": p.Branch, "head": p.Head, "pr": p.Number,
			"cause": fmt.Sprintf("pull request #%d could not land: %s", p.Number, why)}
		if why == githubConflict || why == queue.ConflictReason {
			result, comment = resultConflict, "Closed: it conflicts with the target. Its card runs again."
			extra["card"] = t.cardOfPull(p)
		}
		// The failed run is recorded before the close, so that a restart finds it and a close that failed is only retried: a
		// closed pull request whose record was lost would never be counted.
		if !t.recorded(p) {
			if err := t.write(ctx, now, result, extra); err != nil {
				t.tell(fmt.Sprintf("%s: pull request #%d cannot land (%s); its failed run could not be recorded, so it stays open for now: %v", t.Name, p.Number, why, err))
				continue
			}
		}
		if err := within(ctx, func(ctx context.Context) error { return t.Forge.Close(ctx, p, comment) }); err != nil {
			t.Say(fmt.Sprintf("%s: pull request #%d cannot land (%s) and could not be closed: %v", t.Name, p.Number, why, err))
			continue
		}
		t.mu.Lock()
		delete(t.reports, p.Number)
		t.mu.Unlock()
		t.pulls = slices.DeleteFunc(t.pulls, func(q Pull) bool { return q.Number == p.Number })
		line := fmt.Sprintf("%s: pull request #%d closed and its branch deleted: it could not land (%s)", t.Name, p.Number, why)
		lines = append(lines, line)
	}
	return strings.Join(lines, "; ")
}

// orphan says the pull request's run never got its result to the schedule: no run is under way, no ok record names the pull
// request, and it was opened a day ago or more (the PM decided that the day's look replaces it, so it does not block every
// later audit). One the owner approved or asked changes on is never an orphan.
func (t *Task) orphan(p Pull, now time.Time) bool {
	if p.Approved || p.ChangesRequested || p.Opened.IsZero() || now.Sub(p.Opened) < 24*time.Hour {
		return false
	}
	return !slices.ContainsFunc(t.history, func(r schedule.Record) bool {
		return r.Str("result") == schedule.ResultRunning || r.Str("result") == resultOK && r.Str("branch") == p.Branch && whole(r["pr"]) == p.Number
	})
}

// current is the pull request as GitHub has it now, found only when it is still open at the head and the owner has not
// asked changes: the snapshot Look holds is up to ten minutes old, and a close cannot be taken back.
func (t *Task) current(ctx context.Context, p Pull) (Pull, bool) {
	pulls, err := schedule.Within(ctx, t.Forge.Pulls)
	if err != nil {
		t.tell(fmt.Sprintf("%s: pull request #%d cannot land but could not be read again to close it: %v", t.Name, p.Number, err))
		return Pull{}, false
	}
	i := slices.IndexFunc(pulls, func(q Pull) bool { return q.Number == p.Number && q.Head == p.Head && !q.ChangesRequested })
	if i < 0 {
		return Pull{}, false
	}
	return pulls[i], true
}

// cardOfPull is the card the pull request's ok run audited, "" when its run is not recorded.
func (t *Task) cardOfPull(p Pull) string {
	for _, r := range t.history {
		if r.Str("result") == resultOK && r.Str("branch") == p.Branch && whole(r["pr"]) == p.Number {
			return r.Str("card")
		}
	}
	return ""
}

// conflictRecorded says a conflict run for this head of the pull request is already in the records.
func (t *Task) conflictRecorded(p Pull) bool {
	return slices.ContainsFunc(t.history, func(r schedule.Record) bool {
		return r.Str("result") == resultConflict && r.Str("head") == p.Head && whole(r["pr"]) == p.Number
	})
}

// awaitsResult says a run is going on and the pull request's card is not yet known: a pull request is opened before its
// job ends, and the card comes with the job's result.
func (t *Task) awaitsResult(p Pull) bool {
	return t.cardOfPull(p) == "" && !t.conflictRecorded(p) && slices.ContainsFunc(t.history, func(r schedule.Record) bool { return r.Str("result") == schedule.ResultRunning })
}

// recorded says a failed or conflict run for this head of the pull request is already in the records.
func (t *Task) recorded(p Pull) bool {
	return slices.ContainsFunc(t.history, func(r schedule.Record) bool {
		return (r.Str("result") == resultFailed || r.Str("result") == resultConflict) && r.Str("head") == p.Head && fmt.Sprint(r["pr"]) == fmt.Sprint(p.Number)
	})
}

// openIssue is the open issue with the title, "" when there is none.
func (t *Task) openIssue(title string) string {
	for _, i := range t.issues {
		if i.Title == title {
			return i.Identifier
		}
	}
	return ""
}

// file is the identifier of the open issue with the title, created when there is none.
func (t *Task) file(ctx context.Context, title, text string) (string, error) {
	if id := t.openIssue(title); id != "" {
		return id, nil
	}
	id, err := schedule.Within(ctx, func(ctx context.Context) (string, error) { return t.Tracker.Create(ctx, title, text) })
	if err != nil {
		return "", err
	}
	t.issues = append(t.issues, suite.Issue{Identifier: id, Title: title, Text: text})
	return id, nil
}

// stop files the one issue that stops the audit after FailedInARow paid failures in a row, and records it: the count starts
// again after it.
func (t *Task) stop(ctx context.Context, now time.Time) string {
	failed, stopped := tally(t.history)
	if stopped != nil || len(failed) < FailedInARow {
		return ""
	}
	failed = failed[:FailedInARow]
	id, err := t.file(ctx, stoppedTitle+t.Suffix, stopBody(t.Name, failed))
	if err != nil {
		t.tell(fmt.Sprintf("%s: could not file the stop after %d failed runs in a row: %v", t.Name, FailedInARow, err))
		return ""
	}
	line := fmt.Sprintf("%s: stopped after %d failed runs in a row; %s is open", t.Name, FailedInARow, id)
	if err := t.write(ctx, now, resultStopped, map[string]any{"cost_usd": 0.0, "ref": id, "issue": id}); err != nil {
		line += fmt.Sprintf("; the stop could not be recorded (the open issue still holds the audit): %v", err)
	}
	return line
}

// conflicted are the pull requests a conflict record closed: their run is not a good one.
func (t *Task) conflicted() map[int]bool {
	got := map[int]bool{}
	for _, r := range t.history {
		if r.Str("result") == resultConflict {
			got[whole(r["pr"])] = true
		}
	}
	return got
}

// noGood files one issue when no audit ended ok for NoOKDays, whatever the runs ended as. It does not stop the audit.
func (t *Task) noGood(ctx context.Context, now time.Time) string {
	if t.NoOKDays <= 0 {
		return ""
	}
	since := "none"
	var from time.Time
	if len(t.history) == 0 { // no record at all: the days count from the first look
		if t.firstLook.IsZero() {
			t.firstLook = now
		}
		from = t.firstLook.Truncate(24 * time.Hour)
	} else {
		conflicted := t.conflicted()
		last := t.history[len(t.history)-1] // with no good run at all, the days count from the oldest record
		if i := slices.IndexFunc(t.history, func(r schedule.Record) bool { return r.Str("result") == resultOK && !conflicted[whole(r["pr"])] }); i >= 0 {
			last = t.history[i]
		}
		var ok bool
		if from, ok = schedule.StartedDay(last); !ok {
			return ""
		}
		if last.Str("result") == resultOK && !conflicted[whole(last["pr"])] {
			since = day(last)
			if ended, found := schedule.EndedDay(last); found { // the good audit counts from when it ended: a run over midnight ends a day later
				from = ended
			}
		}
	}
	if int(now.Truncate(24*time.Hour).Sub(from).Hours()/24) < t.NoOKDays {
		return ""
	}
	var newest schedule.Record
	if i := slices.IndexFunc(t.history, func(r schedule.Record) bool { return r.Str("result") != schedule.ResultRunning }); i >= 0 {
		newest = t.history[i]
	}
	// The box did not answer and nothing has run since: the days counted prove nothing of the audit yet.
	if newest.Str("result") == schedule.ResultRefused && newest.Str("reason") == daemon.BoxSilent {
		return ""
	}
	title := fmt.Sprintf(noGoodTitleFormat, t.NoOKDays) + t.Suffix
	if t.openIssue(title) != "" {
		return ""
	}
	id, err := t.file(ctx, title, noGoodBody(t.NoOKDays, since, newest))
	if err != nil {
		t.tell(fmt.Sprintf("%s: could not file the issue for %d days with no good run: %v", t.Name, t.NoOKDays, err))
		return ""
	}
	return fmt.Sprintf("%s: no audit has ended ok for %d days; %s is open", t.Name, t.NoOKDays, id)
}

// Due says whether the audit starts now, beyond the period having passed: what Look read must be whole, no stop issue
// open, no audit pull request waiting, no record of this very second (the run's would replace it) and a card left to audit.
func (t *Task) Due(ctx context.Context, now time.Time) bool {
	return t.clear(ctx, now) && t.after(now) && t.pick(ctx, now) != ""
}

// clear says nothing holds an audit: what Look read is whole, no stop issue is open and no audit pull request waits.
func (t *Task) clear(ctx context.Context, now time.Time) bool {
	if t.dirty { // a run ended in this pass, after Look: its record counts before anything else starts
		t.load(ctx, now)
	}
	if !t.loaded || !t.remoteOK {
		return false
	}
	failed, stopped := tally(t.history)
	if len(failed) >= FailedInARow || stopped != nil && t.isOpen(stopped.Str("issue")) || t.openIssue(stoppedTitle+t.Suffix) != "" {
		return false // the open stop issue holds the audit, whether or not its record was written
	}
	return len(t.pulls) == 0
}

func (t *Task) isOpen(id string) bool {
	return slices.ContainsFunc(t.issues, func(i suite.Issue) bool { return i.Identifier == id })
}

// skip are the cards an open issue of the audit names: left out until the issue is closed.
func (t *Task) skip() []string {
	var cards []string
	for _, i := range t.issues {
		title, ours := strings.CutSuffix(i.Title, t.Suffix)
		if card, ok := cardOf(title); ours && ok {
			cards = append(cards, card)
		}
	}
	slices.Sort(cards)
	return slices.Compact(cards)
}

// pick is the card of the next run, chosen again when ten minutes passed or the cards to skip changed.
func (t *Task) pick(ctx context.Context, now time.Time) string {
	skip := t.skip()
	key := strings.Join(skip, ",")
	if !t.cardAt.IsZero() && now.Sub(t.cardAt) < Recheck && key == t.cardKey {
		return t.card
	}
	t.cardAt, t.cardKey, t.card = now, key, ""
	type chosen struct {
		card  string
		found bool
	}
	got, err := schedule.Within(ctx, func(ctx context.Context) (chosen, error) {
		card, found, err := t.Cards.Next(ctx, skip)
		return chosen{card, found}, err
	})
	switch {
	case err != nil:
		t.tell(fmt.Sprintf("%s: the card to audit could not be chosen, so no audit starts: %v", t.Name, err))
	case !got.found:
		t.tell(fmt.Sprintf("%s: no card to audit", t.Name))
	default:
		t.card = got.card
	}
	return t.card
}

// Claim leaves the scheduler's plain day claim.
func (t *Task) Claim(time.Time) (key, text string) { return "", "" }

// Begun is called once the day is ours: the records are read again once the run is written.
func (t *Task) Begun(time.Time) { t.dirty = true }

// Arguments are the job's: the run's id (the record's own) and the card chosen in Due.
// A rerun's are the conflict's card and the dropped pull request's number.
func (t *Task) Arguments(now time.Time) []string {
	if t.rerun != nil {
		return []string{schedule.RunID(now), t.rerun.card, strconv.Itoa(t.rerun.pr)}
	}
	return []string{schedule.RunID(now), t.card}
}

// within is a call that gives no value, under the daemon's limit.
func within(ctx context.Context, call func(context.Context) error) error {
	_, err := schedule.Within(ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, call(ctx) })
	return err
}
