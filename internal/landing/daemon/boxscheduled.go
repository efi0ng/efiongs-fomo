package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
)

// The scheduled jobs of a project that run its product's code, its suite and its checks, run on its product box. Here the
// box's job service is made to look to the scheduler and its tasks like the one beside the daemon: a start carries the
// job's request, and an ended job's answer is put where the task reads it, the job.json of the job's folder.

// Heard is a product box's job service as the daemon reaches it: a BoxJobs.
type Heard interface {
	JobService
	Heard(id string) (stage *boxjob.Stage, end *boxjob.End)
}

// ScheduledJobs is a product box's job service for the scheduler of its project.
type ScheduledJobs struct {
	Box       Heard
	Records   Records
	LogPrefix string // the project's place in the log store, where a suite's record is copied for those who read it
	Release   func() string
	Dir       string            // the project's job folder
	Folders   map[string]string // a schedule's job kind -> the folder of its answer below Dir
	Passes    Passes            // notes a suite's full pass; nil notes nothing
	Say       func(string)
}

var _ JobService = ScheduledJobs{}

// BoxSilent is why nothing starts on a product box that does not answer; a refused run's record keeps it.
const BoxSilent = "the product box does not answer"

// answerName is the file a task reads in its job's folder.
const answerName = "job.json"

// Unavailable says why no start can be made now: a box that does not answer keeps a schedule's day unused.
func (s ScheduledJobs) Unavailable() string {
	ctx, cancel := context.WithTimeout(context.Background(), CallLimit)
	defer cancel()
	if _, err := s.Box.Running(ctx); err != nil {
		return BoxSilent
	}
	return ""
}

func (s ScheduledJobs) Start(ctx context.Context, id, kind string, args ...string) (Job, error) {
	job, err := s.Box.Start(ctx, id, kind, append(args, boxjob.Scheduled{Job: id, Release: s.Release()}.Args()...)...)
	var refused Refused
	if errors.As(err, &refused) && strings.Contains(refused.Reason, jobs.ArgumentNotAllowed) {
		return job, Refused{"the product box runs an older Factory release"}
	}
	return job, err
}

func (s ScheduledJobs) Running(ctx context.Context) ([]Job, error) { return s.Box.Running(ctx) }

// Get is the box's record of the job. When it has ended, its answer is in its folder below Dir by the time Get returns,
// and no earlier job's is; a job that ran nothing says why in Waited.
func (s ScheduledJobs) Get(ctx context.Context, id string) (Job, error) {
	run, err := s.Box.Get(ctx, id)
	if err != nil {
		return run, err
	}
	if run.ID != id { // the box's word: another job's reply says nothing of this one, which is asked again
		return Job{}, NoAnswer{fmt.Sprintf("the job service answered the ask for %s with the job %q", id, run.ID)}
	}
	if run.State != jobs.StateEnded {
		return run, nil
	}
	_, end := s.Box.Heard(id) // after the answer: what the job said before it ended has arrived with it
	if why := waitWhy(run, end); why != "" {
		run.Waited = "the product box could not run it: " + why
		return run, nil
	}
	folder := s.Folders[run.Kind]
	if folder == "" {
		return run, nil
	}
	if err := s.fetch(ctx, id, folder, end); err != nil { // asked again on the next pass
		return Job{}, NoAnswer{fmt.Sprintf("the answer of %s cannot be had: %v", id, err)}
	}
	return run, nil
}

// fetch puts the job's answer in folder: what its end carries when the box could not keep it, else what the box kept in
// the job's folder of the log store. An answer that is none leaves the folder empty, and the run has no answer.
func (s ScheduledJobs) fetch(ctx context.Context, id, folder string, end *boxjob.End) error {
	var data []byte
	if end != nil {
		data = end.Result
	}
	if data == nil {
		text, found, err := s.Records.Get(ctx, boxjob.AnswerKey(id))
		if err != nil {
			return err
		}
		if found {
			data = []byte(text)
		}
	}
	dir := filepath.Join(s.Dir, folder)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if boxjob.CheckResult(data) != nil {
		return nil
	}
	if folder == landing.SuiteFolder {
		if readable, err := s.keepSuiteRecord(ctx, id, data); err != nil || !readable {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, answerName), data, 0o644)
}

// keepSuiteRecord copies the record of a suite that ran to the project's own place in the log store, where the suite
// task and the history read it: a box writes at the store's root only. A copy that fails is the error, so the run is not
// settled without it. readable is false when the answer's run id cannot name a record, which makes it no answer: it
// becomes part of a key.
func (s ScheduledJobs) keepSuiteRecord(ctx context.Context, id string, data []byte) (readable bool, err error) {
	var answer struct {
		Result *landing.Document `json:"result"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return false, nil
	}
	if answer.Result == nil || answer.Result.RunID == nil {
		return true, nil
	}
	runID := *answer.Result.RunID
	if !jobtoken.ValidID(runID) {
		s.Say(fmt.Sprintf("the answer of %s names a run id that is no plain id, so it is not read", id))
		return false, nil
	}
	if err := s.Records.Put(ctx, landing.RecordKey(s.LogPrefix, runID, true), string(answer.Result.Indented())); err != nil {
		return false, fmt.Errorf("the record cannot be copied for the history: %w", err)
	}
	if s.Passes != nil {
		if err := s.Passes.Suite(ctx, answer.Result.Indented()); err != nil {
			s.Say(fmt.Sprintf("the full pass of %s could not be noted, so a release of its commit needs one more full run: %v", id, err))
		}
	}
	return true, nil
}
