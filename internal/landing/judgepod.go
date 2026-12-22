package landing

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// readTiming is the timing log at path; nil when it is missing or unreadable, which no verdict reads as a clean run.
func readTiming(path string) *quality.TimingLog {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	log, err := quality.ParseTiming(string(text))
	if err != nil {
		return nil
	}
	return log
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// judgeByLanding judges the suite of a pod that left the verdict to the landing (judged_by), and returns the exit status
// and result the rest of the job judges: the result carries the members today's pods write, and its outcome (and the
// status named with it) is suite_red when the suite is red, or the outcome the pod gave for a clean suite when the
// landing finds the suite green. A pod that judged itself, or a result that is no result, comes back as it was, apart
// from a suite_excused of its own, which is dropped.
func (j Job) judgeByLanding(ctx context.Context, d Document, p Prepared, results string, code *int, raw json.RawMessage) (*int, json.RawMessage) {
	result := validResult(raw)
	if result == nil {
		return code, raw
	}
	_, hadOwn := result[suiteExcused]
	if result.text(judgedBy) != judgedByLanding {
		if hadOwn { // the landing alone says what excuses a suite
			delete(result, suiteExcused)
			raw, _ = json.Marshal(result)
		}
		return code, raw
	}
	facts := suiteFacts{Accept: d.AcceptFlaky, Today: j.Now().UTC().Format(time.DateOnly)}
	if n, ok := result.number("suite_rc"); ok {
		facts.SuiteRC = &n
	}
	if n, ok := result.number("rerun_rc"); ok {
		facts.RerunRC = &n
	}
	facts.Suite = readTiming(filepath.Join(results, SuiteLogName))
	facts.RerunLogPresent = fileExists(filepath.Join(results, RerunLogName))
	facts.Rerun = readTiming(filepath.Join(results, RerunLogName))
	j.readProject(ctx, p, &facts)
	v := judgeSuite(facts)

	// The exit status and the pod's own outcome are checked as the pod gave them: only the two agreed ends are judged, and
	// no other disagreement is made to agree (PodOutcome leaves a green status with a different result uncounted).
	own, exit := result.text("outcome"), result.text("outcome")
	if code != nil {
		exit = outcomeOf(*code)
	}
	want, judged := own, false
	if slices.Contains(GreenOutcomes, own) && (exit == "suite_red" || exit == own) { // the handshake, or a clean end
		judged = true
		if !v.Green {
			want = "suite_red"
		}
	}
	if judged && code != nil && want != exit {
		code = ptr(ExitCodes[want])
	}
	set := func(name string, value any) { result[name], _ = json.Marshal(value) }
	set("outcome", want)
	set(suiteExcused, v.Green && facts.SuiteRC != nil && *facts.SuiteRC != 0)
	set("failed_tests", nonNil(v.Failed))
	set("flaky_accepted", nonNil(v.Accepted))
	if v.Expired == nil {
		v.Expired = []expiredEntry{}
	}
	set("flaky_expired", v.Expired)
	if v.Reran {
		set("rerun_passed", nonNil(v.RerunPassed))
		set("rerun_failed", nonNil(v.RerunFailed))
	}
	out, _ := json.Marshal(result)
	return code, out
}

// storeJudged puts the judged result.json in the run's folder on ci-logs over the pod's own, which names the outcome the
// pod gave for a clean suite: what reads runs/<id>/result.json (the baseline, the reports, the slow-test history) sees
// the landing's verdict and its members. A failure is one line; the job record is saved either way.
func (j Job) storeJudged(ctx context.Context, d *Document, raw json.RawMessage) {
	if j.Store == nil || d.RunID == nil || !json.Valid(raw) {
		return
	}
	err := func() error {
		tmp, err := os.MkdirTemp(j.Env.Dir, "judged-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err := os.WriteFile(filepath.Join(tmp, "result.json"), raw, 0o644); err != nil {
			return err
		}
		return j.Store.PutDir(ctx, RecordPath(j.LogPrefix, *d.RunID, d.VerifyOnly), tmp)
	}()
	if err != nil {
		j.Env.Say(fmt.Sprintf("The judged result could not be stored on ci-logs (%v); it holds the pod's own.", err))
	}
}

// readProject fills what the project's settings and the merged commit's known-flaky list give. What cannot be read
// excuses nothing: without the settings only status 0 is green, and without the list no failure is known flaky.
func (j Job) readProject(ctx context.Context, p Prepared, f *suiteFacts) {
	s, err := quality.Load(j.Env.Release, "")
	if err != nil {
		j.Env.Say(fmt.Sprintf("The project's quality settings could not be read (%v); no failing suite is excused.", err))
		return
	}
	f.TestsFailed = s.TestsFailedStatus
	if s.KnownFlaky == "" {
		return
	}
	ctx, done := context.WithTimeout(ctx, seconds(j.Env.Settings.Limits.Command))
	defer done()
	entries, err := s.KnownFlakyAtCtx(ctx, p.Work, orElseText(p.Merge, p.Head))
	if err != nil {
		j.Env.Say(fmt.Sprintf("The known-flaky list could not be read at the merged commit (%v); it excuses nothing.", err))
		return
	}
	f.Flaky = entries
}
