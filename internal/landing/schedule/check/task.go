package check

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

// Result words of a run: the scheduler's own failed, and this task's.
const (
	resultOK     = "ok"     // nothing found
	resultGone   = "gone"   // something found, filed or already filed
	resultFailed = "failed" // the check failed, or its finding could not be filed
)

// Task is one check of a project; it is the Task of one schedule. Make it with New.
type Task struct {
	Name    string        // the check's name: its folder is Dir/Name and its state Dir/Name-filed.json
	Dir     string        // the project's job folder
	Tracker suite.Tracker // files into the project's team, labels and priority
	Say     func(string)

	running bool // a run of this process has begun and its answer is not yet read: its answer is Finish's, not a set left over
}

var _ schedule.Task = (*Task)(nil)

// New is the task of the check name, with the job folder of its project.
func New(name, dir string, tracker suite.Tracker) *Task {
	return &Task{Name: name, Dir: dir, Tracker: tracker, Say: func(string) {}}
}

// pending is a finding whose filing failed: the set, as it was given, kept until it is filed.
type pending struct {
	Finding
	Summary string `json:"summary"`
}

// state is what outlives a run: the set filed last, and the set waiting to be filed.
type state struct {
	Filed   string   `json:"filed"`
	Pending *pending `json:"pending"`
	// Day is the UTC day a waiting set was filed on: that retry is the day's check, so no new one starts the same day.
	Day string `json:"day,omitempty"`
}

func (t *Task) statePath() string { return filepath.Join(t.Dir, t.Name+"-filed.json") }

// load is the state; a file that is missing or cannot be read is an empty one. A finding in the job's answer that is not
// the set filed last is a set still to file, whether or not the state says so: the answer outlives the process, so a
// filing that failed when the state could not be written is not lost with a restart (an issue that did get made is
// found again by its set line, not made twice).
func (t *Task) load() state {
	var s state
	data, err := os.ReadFile(t.statePath())
	if err != nil || json.Unmarshal(data, &s) != nil {
		s = state{}
	}
	if a, ok := t.readAnswer(); ok && !t.running && s.Pending == nil && a.Failed == "" && a.Finding != nil && a.Finding.Key != s.Filed {
		s.Pending = &pending{Finding: *a.Finding, Summary: a.Summary}
	}
	return s
}

// save writes the state whole or not at all, so a crash never leaves half of it.
func (t *Task) save(s state) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := t.statePath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, t.statePath()); err != nil {
		return err
	}
	return nil
}

// marker is the line that names a set in its issue: all of it must match, so the issue for {a, b} is not the one for {a}.
func marker(key string) string { return "Set: `" + key + "`" }

func hasLine(text, line string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

// checkMarker is the line that names the check an issue was filed for, above the set's: two checks may find the same key.
func (t *Task) checkMarker() string { return "Check: `" + t.Name + "`" }

// names says whether an open issue is this check's for the set: its set line matches and its check line is this check's.
// An issue with no check line at all was filed before the line existed, so its check is not known: it counts only when its
// title is the set's.
func (t *Task) names(issue suite.Issue, set, title string) bool {
	text := issue.Text
	if !hasLine(text, set) {
		return false
	}
	if hasLine(text, t.checkMarker()) {
		return true
	}
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Check: `") {
			return false // another check's
		}
	}
	return issue.Title == title
}

// file is the identifier of the open issue that names the set, or of the one created; the text it is created with is
// the set's own, ending with its marker.
func (t *Task) file(ctx context.Context, p pending) (string, error) {
	open, err := schedule.Within(ctx, t.Tracker.Open)
	if err != nil {
		return "", err
	}
	line := marker(p.Key)
	for _, issue := range open {
		if t.names(issue, line, p.Title) {
			return issue.Identifier, nil
		}
	}
	return schedule.Within(ctx, func(ctx context.Context) (string, error) {
		return t.Tracker.Create(ctx, p.Title, p.Text+"\n\n"+t.checkMarker()+"\n"+line)
	})
}

// Look files the set a failed filing kept, the same one each pass: the check is not run again for it.
func (t *Task) Look(ctx context.Context, now time.Time) string {
	s := t.load()
	if s.Pending == nil {
		return ""
	}
	head := fmt.Sprintf("%s: %s (filing retried)", t.Name, s.Pending.Summary)
	id, err := t.file(ctx, *s.Pending)
	if err != nil {
		return fmt.Sprintf("%s; not filed: %v", head, err)
	}
	s.Filed, s.Pending, s.Day = s.Pending.Key, nil, now.UTC().Format(time.DateOnly)
	if err := t.save(s); err != nil {
		return fmt.Sprintf("%s; filed %s, but the state could not be written: %v", head, id, err)
	}
	return fmt.Sprintf("%s; filed %s", head, id)
}

// Due is true unless a filing waits or was retried today: the scheduler's period and its day claim decide the rest.
func (t *Task) Due(_ context.Context, now time.Time) bool {
	s := t.load()
	return s.Pending == nil && s.Day != now.UTC().Format(time.DateOnly)
}

// Claim leaves the scheduler's plain day claim.
func (t *Task) Claim(time.Time) (key, text string) { return "", "" }

func (t *Task) Begun(time.Time) { t.running = true }

func (t *Task) readAnswer() (Answer, bool) {
	var a Answer
	data, err := os.ReadFile(filepath.Join(t.Dir, t.Name, AnswerName))
	return a, err == nil && json.Unmarshal(data, &a) == nil
}

// Finish reads the ended job's answer. An answer an earlier run left is no answer: the run failed.
func (t *Task) Finish(ctx context.Context, job daemon.Job, _ time.Time) (schedule.Outcome, error) {
	failed := func(line string) (schedule.Outcome, error) {
		return schedule.Outcome{Result: resultFailed, Line: fmt.Sprintf("%s: %s", t.Name, line)}, nil
	}
	defer func() { t.running = false }()
	a, ok := t.readAnswer()
	switch {
	case !ok || !a.madeBy(job.Started):
		code := "unknown"
		if job.ExitCode != nil {
			code = fmt.Sprint(*job.ExitCode)
		}
		return failed(fmt.Sprintf("the job ended (exit status %s) without an answer of its own", code))
	case a.Failed != "":
		return failed("the check failed: " + a.Failed)
	}
	s := t.load()
	if a.Finding == nil {
		s.Filed, s.Pending = "", nil // a cleared set is forgotten: the same one found later is new
		out := schedule.Outcome{Result: resultOK, Line: fmt.Sprintf("%s: %s", t.Name, a.Summary)}
		if err := t.save(s); err != nil {
			out.Line += fmt.Sprintf("; the state could not be written: %v", err)
		}
		return out, nil
	}
	out := schedule.Outcome{Result: resultGone, Line: fmt.Sprintf("%s: %s", t.Name, a.Summary)}
	if a.Finding.Key == s.Filed && s.Pending == nil {
		return out, nil // the set filed last: nothing to file
	}
	p := pending{Finding: *a.Finding, Summary: a.Summary}
	if s.Pending != nil && s.Pending.Key == p.Key {
		p = *s.Pending // a run found going on again after a restart: the set as it was first given
	}
	id, err := t.file(ctx, p)
	if err != nil { // the set waits for the next pass; the failure is the day's
		s.Pending = &p
		out.Result, out.Line = resultFailed, out.Line+fmt.Sprintf("; not filed: %v", err)
		if err := t.save(s); err != nil {
			out.Line += fmt.Sprintf("; the set could not be kept: %v", err)
		}
		return out, nil
	}
	s.Filed, s.Pending, out.Ref = p.Key, nil, id
	out.Line += "; filed " + id
	if err := t.save(s); err != nil { // the issue is open: the next run finds it by its set line
		out.Line += fmt.Sprintf("; the state could not be written: %v", err)
	}
	return out, nil
}
