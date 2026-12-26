// Package schedule is one project's timed jobs: each schedule starts a job of the job service once in its period and
// keeps what happened as records in the log store. The records are the only state: a restarted daemon reads them to
// know what ran last and to take up a run that was going on. A job is always a job of the service, never the daemon's
// own work, so a landing never waits for one.
//
// The rules, in the order a pass meets them:
//
//   - At most one attempt for a schedule and UTC day, whatever its period: the day is claimed in the log store
//     (sweep-days/<name>/<day>.json, written only when absent) before anything starts, and when the claim cannot be
//     written nothing runs.
//   - The record (sweeps/<name>/<run id>.json) says running before the job service is asked to start, so no job runs
//     without a record, and is rewritten when the run ends, whatever ends it.
//   - A run found going on after a restart is taken up again. The service answering that it has no record of the job
//     makes the run lost; an ask that fails or times out leaves it running and is made again on the next pass.
//   - A task with reruns (Rerunner) may start again in a day already used, by a claim and job id of its own, as often as
//     the task allows; on a day not yet used its rerun is the day's run.
//   - A lost or refused run leaves the period free. A reason for not starting is recorded once, judged from the newest
//     record and not from memory.
//   - One run at a time for the project, and one start a pass.
//   - A job that ran nothing (a product box that could not run it) is a refused run: it is tried again on a later day, its
//     own day's claim standing.
//   - While an update holds the projects nothing is claimed; the update's guard is taken only around the start, and no
//     call to the log store is made under it.
package schedule

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// Store is the log store as the schedule uses it: keys are below the project's place in it.
type Store interface {
	// Sync fills folder with the objects under prefix whose names match one of the comma-separated globs in only.
	Sync(ctx context.Context, prefix, folder, only string) error
	Put(ctx context.Context, key, text string) error
	// PutIfAbsent writes only when the key holds nothing; made is false when it was there.
	PutIfAbsent(ctx context.Context, key, text string) (made bool, err error)
	// Get is the object's text; ok is false when there is none.
	Get(ctx context.Context, key string) (text string, ok bool, err error)
}

// scan is how many of a schedule's newest records are looked at for the last run that used its period up.
const scan = 30

// Scheduler is one project's. Make it with New.
type Scheduler struct {
	Sweeps []daemon.Schedule
	// Tasks are the schedules' own rules, by schedule name; a schedule with none is the plain one.
	Tasks  map[string]Task
	Prefix string // the project's place in the log store: "." is its root
	Folder string // where the records are synced to
	Store  Store
	Jobs   daemon.JobService
	// On are the job services of the schedules that do not run on Jobs, by schedule name: a product box's.
	On map[string]daemon.JobService
	// Hold says whether an update holds the projects; when it does not, release must be called once a start is made.
	Hold func() (release func(), holding bool)
	Now  func() time.Time
	Say  func(string)

	adopted   map[string]bool   // a schedule whose records were read for a run going on; one that could not be read starts nothing
	running   map[string]Record // a schedule -> its running record
	ended     map[string]string // a run that ended but whose record could not be rewritten yet: its result, not decided twice
	endedAs   map[string]Record
	last      map[string]time.Time // a schedule's newest counted record's day, read once and kept up by this process's own writes
	noLast    map[string]bool      // read, and none counts
	tried     map[string]string    // a schedule -> the day it claimed
	unclaimed map[string]time.Time // a rerun's claim that was already there with no record, by when it was first seen: no start is made under it until it is abandoned
	told      map[string]bool
	noted     map[string]string // a schedule -> the reason for not starting it that this process has judged
}

// New is the scheduler of a project's schedules.
func New(sweeps []daemon.Schedule, prefix, folder string, store Store, jobs daemon.JobService) *Scheduler {
	return &Scheduler{Sweeps: sweeps, Prefix: prefix, Folder: folder, Store: store, Jobs: jobs,
		Now: time.Now, Say: func(string) {}, running: map[string]Record{}, ended: map[string]string{}, endedAs: map[string]Record{},
		last: map[string]time.Time{}, noLast: map[string]bool{}, tried: map[string]string{}, unclaimed: map[string]time.Time{}, told: map[string]bool{},
		adopted: map[string]bool{}, noted: map[string]string{}}
}

// Within is a call under the daemon's 30-second limit: whatever it does, it is cancelled when the limit passes.
func Within[T any](ctx context.Context, call func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, daemon.CallLimit)
	defer cancel()
	return call(ctx)
}

// Tick is one pass between landings, the loop's Sweeps hook: it takes up and settles the run going on, then starts the
// first schedule that is due. A schedule that crashes or fails stops neither the next nor the landing.
func (s *Scheduler) Tick(ctx context.Context) (string, error) {
	now := s.Now().UTC()
	var lines []string
	add := func(line string) {
		if line != "" {
			lines = append(lines, line)
		}
	}
	for _, sw := range s.Sweeps {
		if t := s.Tasks[sw.Name]; t != nil {
			add(s.guarded("sweep "+sw.Name+", looking", func() string { return t.Look(ctx, now) }))
		}
	}
	s.adopt(ctx)
	for _, sw := range s.Sweeps {
		if _, going := s.running[sw.Name]; going {
			add(s.guarded("sweep "+sw.Name+", reading its job", func() string { return s.settle(ctx, sw) }))
		}
	}
	for _, sw := range s.Sweeps { // a run of a schedule the project no longer has holds nothing back
		if _, going := s.running[sw.Name]; going {
			return strings.Join(lines, "; "), nil
		}
	}
	for _, sw := range s.Sweeps {
		if !s.adopted[sw.Name] {
			continue
		}
		begun := false
		line := s.guarded("sweep "+sw.Name, func() string {
			run, rerun, extra := s.starts(ctx, sw, now)
			if !run {
				return ""
			}
			begun = true
			return s.begin(ctx, sw, now, rerun, extra)
		})
		if begun {
			add(line)
			break
		}
	}
	return strings.Join(lines, "; "), nil
}

func (s *Scheduler) guarded(label string, step func() string) (line string) {
	defer func() {
		if crash := recover(); crash != nil {
			s.Say(fmt.Sprintf("%s: crashed: %v", label, crash))
			line = ""
		}
	}()
	return step()
}

// read syncs a schedule's records into folder and gives its newest, newest first.
func (s *Scheduler) read(ctx context.Context, folder, name string, limit int) ([]Record, error) {
	if err := SyncRecords(ctx, s.Store, s.Prefix, folder, name); err != nil { // an old copy must not say a schedule has not run
		return nil, fmt.Errorf("the records of %s could not be read: %w", name, err)
	}
	return ReadRecords(folder, name, limit), nil
}

// adopt reads, for each schedule not yet read, its newest record for a run that was going on when the daemon last
// stopped. A schedule whose records cannot be read starts nothing and is read again next pass; the others go on.
func (s *Scheduler) adopt(ctx context.Context) {
	for _, sw := range s.Sweeps {
		if s.adopted[sw.Name] {
			continue
		}
		recs, err := s.read(ctx, s.Folder, sw.Name, 1)
		if err != nil {
			if key := "adopt " + sw.Name + " " + err.Error(); !s.told[key] {
				s.told[key] = true
				s.Say(fmt.Sprintf("%s: not started until its records can be read: %v", sw.Name, err))
			}
			continue
		}
		if len(recs) > 0 && recs[0].Str("result") == ResultRunning {
			s.running[sw.Name] = recs[0]
		}
		s.adopted[sw.Name] = true
	}
}

func (s *Scheduler) holding() bool {
	if s.Hold == nil {
		return false
	}
	release, holding := s.Hold()
	if !holding && release != nil {
		release()
	}
	return holding
}

// lastDay is the UTC day of the newest record that used the period up; ok is false when none did.
func (s *Scheduler) lastDay(ctx context.Context, name string) (day time.Time, ok bool, err error) {
	if d, known := s.last[name]; known {
		return d, true, nil
	}
	if s.noLast[name] {
		return time.Time{}, false, nil
	}
	recs, err := s.read(ctx, s.Folder, name, scan)
	if err != nil {
		return time.Time{}, false, err
	}
	for _, r := range recs {
		if Counts(r) {
			if d, has := StartedDay(r); has {
				s.last[name] = d
				return d, true, nil
			}
		}
	}
	s.noLast[name] = true
	return time.Time{}, false, nil
}

func (s *Scheduler) forgetLast(name string) {
	delete(s.last, name)
	delete(s.noLast, name)
}

// abandonedAfter is how long a rerun's claim with no record is waited for before the next attempt is claimed: another
// host that just made it writes its record within moments, and its records are read again by then.
const abandonedAfter = 10 * time.Minute

// starts says whether the schedule runs now, its day claimed: the period has passed, nothing holds the projects and the
// claim is ours. A task with reruns (Rerunner) may start again in a day already used, by its own claim; on a day with no
// attempt yet its rerun is the day's run, the period or not.
func (s *Scheduler) starts(ctx context.Context, sw daemon.Schedule, now time.Time) (run bool, rerun *Rerun, extra bool) {
	day := dayOf(now)
	if sw.Days <= 0 {
		return false, nil, false
	}
	used, due := s.tried[sw.Name] == day, s.tried[sw.Name] != day // used: an attempt began today; due: the period has passed
	if !used {
		last, ok, err := s.lastDay(ctx, sw.Name)
		if err != nil {
			s.Say(err.Error())
			return false, nil, false
		}
		today := now.Truncate(24 * time.Hour)
		used = ok && last.Equal(today)
		due = !used && (!ok || int(today.Sub(last).Hours()/24) >= sw.Days)
	}
	task := s.Tasks[sw.Name]
	if rr, ok := task.(Rerunner); ok {
		abandoned := func(key string) bool {
			seen, taken := s.unclaimed[key]
			return taken && now.Sub(seen) >= abandonedAfter
		}
		if r, wanted := rr.Rerun(ctx, now, used, abandoned); wanted {
			rerun = &r
		}
	}
	if rerun == nil && (!due || task != nil && !task.Due(ctx, now)) {
		return false, nil, false
	}
	if !s.ready(ctx, sw, now) || s.holding() {
		return false, nil, false
	}
	key, text := path.Join(claimsFolder, sw.Name, day+".json"), Record{"sweep": sw.Name, "day": day, "at": stamp(now)}.text()
	if task != nil {
		if k, t := task.Claim(now); k != "" { // a task with no claim of its own leaves the plain one
			key, text = k, t
		}
	}
	extra = rerun != nil && used
	if extra {
		if _, taken := s.unclaimed[rerun.Key]; taken { // its claim is there and no record shows a run: it is waited for, then passed over
			return false, nil, false
		}
		key = rerun.Key
		text = Record{"sweep": sw.Name, "day": day, "at": stamp(now)}.with(rerun.Fields).text()
	}
	made, err := Within(ctx, func(ctx context.Context) (bool, error) {
		return s.Store.PutIfAbsent(ctx, path.Join(s.Prefix, key), text)
	})
	if err != nil { // no claim, no run: a schedule that went on would rent a paid pod every pass
		s.Say(fmt.Sprintf("%s: the day's claim could not be written, so there is no run this pass: %v", sw.Name, err))
		return false, nil, false
	}
	s.tried[sw.Name] = day // made, or already there (another host took the day)
	if !made && extra {
		s.unclaimed[rerun.Key] = now
	}
	return made, rerun, extra
}

// ready is the last word before the day is claimed: false when the job service cannot be used from here or the task knows
// a reason the run cannot start. The day is not used up: it may be possible this same day. The reason is recorded once,
// judged from the schedule's newest record, so a restart does not say it again.
func (s *Scheduler) ready(ctx context.Context, sw daemon.Schedule, now time.Time) bool {
	reason := ""
	if asked, ok := s.service(sw.Name).(interface{ Unavailable() string }); ok {
		reason = asked.Unavailable()
	}
	if blocker, ok := s.Tasks[sw.Name].(Blocker); ok && reason == "" {
		reason = blocker.Blocked(ctx, now)
	}
	if reason == "" {
		delete(s.noted, sw.Name)
		return true
	}
	if s.noted[sw.Name] == reason {
		return false
	}
	recs, err := s.read(ctx, s.Folder, sw.Name, 1)
	if err != nil {
		s.Say(fmt.Sprintf("%s: not started (%s), and %v", sw.Name, reason, err))
		return false
	}
	s.noted[sw.Name] = reason
	if len(recs) == 0 || recs[0].Str("result") != ResultRefused || recs[0].Str("reason") != reason {
		s.write(ctx, sw, s.document(sw, now, &now, ResultRefused, map[string]any{"reason": reason}))
		s.Say(fmt.Sprintf("%s: not started: %s", sw.Name, reason))
	}
	return false
}

func (s *Scheduler) document(sw daemon.Schedule, started time.Time, ended *time.Time, result string, extra map[string]any) Record {
	return NewRecord(sw.Name, sw.Task, sw.Days, started, ended, result, extra)
}

// write puts the record in the log store; false (said) when it cannot be.
func (s *Scheduler) write(ctx context.Context, sw daemon.Schedule, r Record) bool {
	if err := PutRecord(ctx, s.Store, s.Prefix, sw.Name, r); err != nil {
		s.Say(fmt.Sprintf("%s: its record could not be written: %v", sw.Name, err))
		return false
	}
	return true
}

// begin writes the running record, then starts the job: each only when the one before succeeded. The update's guard
// is held only around the start itself.
func (s *Scheduler) begin(ctx context.Context, sw daemon.Schedule, now time.Time, rerun *Rerun, extra bool) string {
	if t := s.Tasks[sw.Name]; t != nil {
		t.Begun(now)
	}
	id := sw.Kind + "-" + now.Format("20060102")
	marks := map[string]any{}
	if rerun != nil {
		maps.Copy(marks, rerun.Fields)
	}
	if extra { // its own job id: the day's was used by the scheduled run
		id += rerun.Job
		marks[Again] = true
	}
	marks["job"] = id
	running := s.document(sw, now, nil, ResultRunning, marks)
	if !s.write(ctx, sw, running) {
		return "" // nothing is started without its record; the day's claim stands
	}
	s.last[sw.Name] = now.Truncate(24 * time.Hour)
	delete(s.noLast, sw.Name)
	refuse := func(reason string) string {
		s.forgetLast(sw.Name)
		refused := Record{}
		for k, v := range running {
			refused[k] = v
		}
		refused["ended"], refused["result"], refused["reason"] = stamp(now), ResultRefused, reason
		if !s.write(ctx, sw, refused) { // the running record stands: settle writes the refusal again next pass
			s.running[sw.Name], s.endedAs[sw.Name], s.ended[sw.Name] = running, Record{"ended": refused["ended"], "result": ResultRefused, "reason": reason}, ""
		}
		s.Say(fmt.Sprintf("%s: not started: %s", sw.Name, reason))
		return ""
	}
	var args []string
	if starter, ok := s.Tasks[sw.Name].(Starter); ok {
		args = starter.Arguments(now)
	}
	held, err := s.start(ctx, s.service(sw.Name), id, sw.Kind, args)
	if held { // an update took the hold since the claim: this day's run is the cost
		return refuse("an update holds the projects")
	}
	if refused, ok := err.(daemon.Refused); ok {
		return refuse(refused.Reason)
	}
	if err != nil { // whether it started is not known: the next pass asks
		s.Say(fmt.Sprintf("%s: the job service did not answer the start of %s: %v", sw.Name, id, err))
	}
	s.running[sw.Name] = running
	return fmt.Sprintf("%s: started job %s", sw.Name, id)
}

// service is the job service the schedule's runs are on.
func (s *Scheduler) service(name string) daemon.JobService {
	if on := s.On[name]; on != nil {
		return on
	}
	return s.Jobs
}

// start asks the job service to start the job with the update's guard held, released on every way out: held is true when
// an update holds the projects and nothing was asked.
func (s *Scheduler) start(ctx context.Context, service daemon.JobService, id, kind string, args []string) (held bool, err error) {
	if s.Hold != nil {
		release, holding := s.Hold()
		if holding {
			return true, nil
		}
		if release != nil {
			defer release()
		}
	}
	_, err = Within(ctx, func(ctx context.Context) (daemon.Job, error) { return service.Start(ctx, id, kind, args...) })
	return false, err
}

// settle reads the job of the run the schedule has going and, when it has ended, rewrites its record. A line, or "".
func (s *Scheduler) settle(ctx context.Context, sw daemon.Schedule) string {
	rec := s.running[sw.Name]
	end, line, done := s.outcome(ctx, sw, rec)
	if !done {
		return ""
	}
	ended := s.Now().UTC()
	out := Record{}
	for k, v := range rec {
		out[k] = v
	}
	out["ended"] = stamp(ended)
	for k, v := range end {
		out[k] = v
	}
	if !s.write(ctx, sw, out) {
		s.endedAs[sw.Name], s.ended[sw.Name] = end, line // rewritten next pass, not the run finished again
		return ""
	}
	delete(s.running, sw.Name)
	delete(s.endedAs, sw.Name)
	delete(s.ended, sw.Name)
	s.forgetLast(sw.Name) // read again from the records: a lost run did not use the period up
	return line
}

// outcome is what the run ended with, in the fields it changes; done is false while it runs or cannot be asked.
func (s *Scheduler) outcome(ctx context.Context, sw daemon.Schedule, rec Record) (fields Record, line string, done bool) {
	if end, ok := s.endedAs[sw.Name]; ok {
		return end, s.ended[sw.Name], true
	}
	id := rec.Str("job")
	job, err := Within(ctx, func(ctx context.Context) (daemon.Job, error) { return s.service(sw.Name).Get(ctx, id) })
	switch err.(type) {
	case nil:
	case daemon.Unknown:
		return Record{"result": ResultLost}, fmt.Sprintf("%s: the job service has no record of job %s: lost", sw.Name, id), true
	default: // an ask that fails or times out is no answer: the run stays running
		if key := sw.Name + " " + err.Error(); !s.told[key] {
			s.told[key] = true
			s.Say(fmt.Sprintf("%s: the job service did not answer, so %s stays running: %v", sw.Name, id, err))
		}
		return nil, "", false
	}
	switch {
	case job.State == "running":
		return nil, "", false
	case job.State != "ended":
		why := ""
		if job.Error != "" {
			why = " (" + job.Error + ")"
		}
		return Record{"result": resultFailed, "ref": job.ID, "job_state": job.State}, fmt.Sprintf("%s: job %s %s%s", sw.Name, job.ID, job.State, why), true
	case job.Waited != "": // nothing ran: no task reads it, and a refused run leaves the period free for another day
		return Record{"result": ResultRefused, "reason": job.Waited, "ref": job.ID}, fmt.Sprintf("%s: job %s ran nothing (%s); it is tried again another day", sw.Name, job.ID, job.Waited), true
	case s.Tasks[sw.Name] != nil: // the task reads what the job left, whatever its exit status
		end, line := s.finish(ctx, s.Tasks[sw.Name], sw, job)
		return end, line, true
	case job.ExitCode != nil && *job.ExitCode == 0:
		return Record{"result": resultOK, "ref": job.ID}, fmt.Sprintf("%s: %s", sw.Name, resultOK), true
	}
	return Record{"result": resultFailed, "ref": job.ID}, fmt.Sprintf("%s: job %s ended with an error", sw.Name, job.ID), true
}

// Status is one line for each schedule, for `landing daemon check`: its last run and the day it is next due. It reads
// the records into a folder of its own that it removes, and writes nothing to the log store.
func (s *Scheduler) Status(ctx context.Context) []string {
	folder, err := os.MkdirTemp("", "schedule-")
	if err != nil {
		return []string{"schedules: no folder to read the records into: " + err.Error()}
	}
	defer os.RemoveAll(folder)
	today := s.Now().UTC().Truncate(24 * time.Hour)
	var lines []string
	for _, sw := range s.Sweeps {
		head := fmt.Sprintf("schedule %s (job kind %s): ", sw.Name, sw.Kind)
		recs, err := s.read(ctx, folder, sw.Name, scan)
		if err != nil {
			lines = append(lines, head+err.Error())
			continue
		}
		var last Record
		for _, r := range recs {
			if Counts(r) {
				last = r
				break
			}
		}
		next := "off"
		if sw.Days > 0 {
			due := today
			if day, ok := StartedDay(last); last != nil && ok {
				due = day.AddDate(0, 0, sw.Days)
			}
			if due.Before(today) {
				due = today
			}
			next = fmt.Sprintf("every %d days, next due %s", sw.Days, due.Format("2006-01-02"))
		}
		running := ""
		if len(recs) > 0 && recs[0].Str("result") == ResultRunning {
			running = ", running now"
		}
		lines = append(lines, fmt.Sprintf("%slast %s%s; %s", head, describe(last), running, next))
	}
	return lines
}
