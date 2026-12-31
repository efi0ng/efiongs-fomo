package landing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// SuitePlan names the whole-suite run, which has no plan of its own.
const SuitePlan = "scheduled"

// staticExcerptChars is how much of the static checks' output the result keeps.
const staticExcerptChars = 3000

// stoppedSaveLimit is how long an interrupted run may take to write its record before it is killed.
const stoppedSaveLimit = 20 * time.Second

// Job is one landing run's host side: it prepares the commits, rents the pod, judges what the pod left and writes the
// document. The functions are the real ones unless a test sets others.
type Job struct {
	Env    Env
	Rental Rental // By, Deps, KeyFile, Command and Cistore; the run's id is set here
	Store  Store  // ci-logs, for the job's record; nil: none is kept
	// LogPrefix is the project's place in ci-logs for the job's record: "." or "" is its root.
	LogPrefix string
	Now       func() time.Time
	// RunID is the run's id where whoever asked made it; "": made from the plan, the head and Now.
	RunID string
	// KeepNoRecord leaves the job's record to whoever runs the job (a product box keeps it in the run's own folder).
	KeepNoRecord bool

	Prepare      func(context.Context, Request) (Prepared, error)
	PrepareSuite func(context.Context, string) (Prepared, error)
	Rent         func(context.Context, Prepared, Rental) (Leased, error)
}

// NewJob is the real thing for an Env and a Rental.
func NewJob(e Env, r Rental, store Store) Job {
	return Job{Env: e, Rental: r, Store: store, Now: time.Now, Prepare: e.Prepare, PrepareSuite: e.PrepareSuite, Rent: e.Rent}
}

func (j Job) started() string {
	return j.Now().UTC().Format("2006-01-02T15:04:05Z")
}

// Test is a pull request's run: the request pins the head and the base. The document is the whole answer; a run with a
// run id has already been saved.
func (j Job) Test(ctx context.Context, req Request) Document {
	d := NewDocument(req.Plan, req.Branch, req.Target, req.AcceptFlaky, false, false, j.started())
	p, err := j.Prepare(ctx, req)
	return j.execute(ctx, d, p, err)
}

// Suite is the whole suite of the target's head. scheduled marks the daemon's own run: it alone is a verdict for the
// target.
func (j Job) Suite(ctx context.Context, target string, scheduled bool) Document {
	return j.whole(ctx, target, true, scheduled)
}

// FullRun is the whole suite for a release to rest on: no failure is accepted as known flaky.
func (j Job) FullRun(ctx context.Context, target string) Document {
	return j.whole(ctx, target, false, false)
}

func (j Job) whole(ctx context.Context, target string, acceptFlaky, scheduled bool) Document {
	d := NewDocument(SuitePlan, target, target, acceptFlaky, true, scheduled, j.started())
	p, err := j.PrepareSuite(ctx, target)
	p.Request.Plan, p.Request.AcceptFlaky = SuitePlan, acceptFlaky
	return j.execute(ctx, d, p, err)
}

// execute is the run from what Prepare gave to the saved document.
func (j Job) execute(ctx context.Context, d Document, p Prepared, prepErr error) Document {
	say := j.Env.Say
	if prepErr != nil {
		j.stop(&d, p, prepErr)
		d.UnfitStop = ptr(false) // no pod was asked for, so none was unfit
		scope := p.Scope
		if scope.Key == "" { // none was worked out: the document says full, as the scope's default does
			scope = Scope{Key: Full}
		}
		d.Scope, d.SelectedTests = ptr(scope.Key), nonNil(scope.Tests)
		d.ScopeUncovered, d.ScopeNote = ptr(scope.Uncovered), ptr(scope.Note)
		say("land: STOPPED: " + d.Message)
		return d
	}
	d.Scope, d.SelectedTests = ptr(p.Scope.Key), nonNil(p.Scope.Tests)
	d.ScopeUncovered, d.ScopeNote = ptr(p.Scope.Uncovered), ptr(p.Scope.Note)
	d.BranchHead = ptr(p.Head)
	runID := j.RunID
	if runID == "" {
		runID = RunID(d.Plan, p.Head, j.Now())
	}
	d.RunID = ptr(runID)
	defer func() {
		saving := ctx
		if ctx.Err() != nil { // an interrupted run still leaves its record, within the time the job has to end
			var done context.CancelFunc
			saving, done = context.WithTimeout(context.WithoutCancel(ctx), stoppedSaveLimit)
			defer done()
		}
		if !j.KeepNoRecord {
			d.Save(saving, j.Store, j.LogPrefix, j.Env.Dir, say)
		}
		say("land: " + d.Message)
	}()

	if p.Scope.Key == None {
		d.Base = text(p.Base)
		d.Finish("tested", "This change needs no tests or static checks.")
		if p.Tree != "" {
			d.Tree = text(p.Tree)
		}
		d.ResultRead = ptr(true)
		j.figures(&d, p, quality.LandingArgs{Root: p.Work, Base: p.Base, Head: p.Head, RunID: runID})
		return d
	}
	rental := j.Rental
	rental.RunID, rental.VerifyOnly, rental.Now = runID, d.VerifyOnly, j.Now
	rental.LogPrefix = j.LogPrefix
	leased, err := j.Rent(ctx, p, rental)
	if leased.Close != nil {
		defer leased.Close()
	}
	if (leased.Report.End != "" || leased.Report.Pods != nil) && (err == nil || leased.Report.TotalUSD != 0) { // the lease ran: its cost is known; a stop names a cost only when there is one
		d.CostUSD = ptr(RoundDollars(leased.Report.TotalUSD))
	}
	d.UnfitStop = ptr(leased.UnfitStop())
	if leased.Report.Pods != nil {
		d.Pods = leased.Report.Pods
	}
	if leased.Report.FailedStarts != nil {
		d.FailedStarts = leased.Report.FailedStarts
	}
	if err != nil {
		j.stop(&d, p, err)
		return d
	}
	j.judge(ctx, &d, p, leased)
	if d.Outcome == "tested" && len(j.Env.Settings.AfterPass) > 0 {
		d.SlowTestsFiled = ptr(j.afterPass(ctx, d, p, leased))
	}
	j.sayRun(d)
	return d
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// stop is a run that ended before a pod gave a result, in plain words: stopped, or merge_conflict (which carries the
// commits the conflict was found between, as a result of that pair is).
func (j Job) stop(d *Document, p Prepared, err error) {
	var s *Stopped
	if !errors.As(err, &s) {
		s = stopped("%v", err)
	}
	d.Finish(s.Outcome, plain(s.Reason))
	if s.Outcome == "merge_conflict" {
		d.BranchHead, d.Base = ptr(p.Head), text(p.Base)
	}
}

// judge reads what the pod left (judgeByLanding first, for a pod that leaves the suite's verdict to it): the exit status, the result and the pins decide the outcome, and the result's own
// figures fill the document.
func (j Job) judge(ctx context.Context, d *Document, p Prepared, leased Leased) {
	say := j.Env.Say
	code, raw := j.judgeByLanding(ctx, *d, p, leased.Results, leased.Outcome.Code, leased.Outcome.Result)
	outcome := PodOutcome(code, raw)
	pins := Pins{Head: p.Head, Target: p.Base, Alone: d.Branch == d.Target}
	problem := Uncounted(outcome, raw, pins)
	if parsePodResult(raw) != nil && problem != "" {
		say(fmt.Sprintf("The pod's result does not count (%s): it is no green run and no verdict.", problem))
	}
	outcome = ConfirmedOutcome(outcome, raw, problem, say)
	result := validResult(raw)
	switch {
	case outcome == "tested" && d.VerifyOnly:
		say("The pod said tested for a whole-suite run.")
		outcome = "result_unreadable"
	case outcome == "tested" && p.Scope.Key == StaticOnly && (result == nil || result.rc("static_rc", -1) != 0):
		say("The pod did not run the required static checks.")
		outcome = "result_unreadable"
	}
	if result == nil {
		result = podResult{}
	}
	rep := reportingFields(result)
	for _, note := range rep.Notes {
		say(note)
	}
	if result.text(judgedBy) == judgedByLanding {
		j.storeJudged(ctx, d, raw)
	}
	d.ResultRead = ptr(problem == "")
	if commit := result.text("commit"); commit != "" {
		d.Commit = ptr(commit)
	}
	d.Tree, d.Base = result["tree"], result["base"]
	if outcome == "verified" && len(d.Tree) == 0 && p.Tree != "" { // a whole suite tested the head's own tree
		d.Tree = text(p.Tree)
	}
	if n, ok := result.number("rerun_rc"); ok {
		d.RerunRC = ptr(n)
	}
	d.RerunS, d.FlakyExpired, d.Pod = rep.RerunS, rep.FlakyExpired, rep.Pod
	d.FailedTests, d.FlakyAccepted = nonNil(result.list("failed_tests")), nonNil(result.list("flaky_accepted"))
	d.RerunPassed, d.RerunFailed = nonNil(result.list("rerun_passed")), nonNil(result.list("rerun_failed"))
	if len(leased.Outcome.Fitness) > 0 {
		d.Fitness = leased.Outcome.Fitness
	}
	if leased.Outcome.CILogs != "" {
		d.CILogs = ptr(leased.Outcome.CILogs)
	}
	d.Finish(outcome, OutcomeWords(outcome, d.Target))

	args := quality.LandingArgs{Root: p.Work, Base: rep.Base, Head: p.Head, Outcome: outcome, RunID: *d.RunID, FlakyRef: orElseText(p.Merge, p.Head)}
	if len(raw) > 0 && json.Valid(raw) {
		args.ResultFile = filepath.Join(leased.Results, "result.json")
		_ = os.WriteFile(args.ResultFile, raw, 0o644) // the figures read what the verdict judged
	}
	args.LogFile = quality.SuiteLog(leased.Results)
	if contains(RedOutcomes, outcome) {
		name := "pytest.out"
		if outcome == "static_red" {
			name = "static.out"
		}
		args.OutFile = filepath.Join(leased.Results, name)
		if outcome == "static_red" {
			out, _ := os.ReadFile(args.OutFile) // none kept: the excerpt is empty
			d.StaticFindings = ptr(staticExcerpt(string(out)))
		}
	}
	j.figures(d, p, args)
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func orElseText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// staticExcerpt is the head of the static checks' own output: the check lines come first, so what is cut is the tail
// of the findings. It is counted in characters, line ends are \n and the whitespace trimmed is Python's.
func staticExcerpt(text string) string {
	text = strings.TrimFunc(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), pySpace)
	if utf8.RuneCountInString(text) <= staticExcerptChars {
		return text
	}
	cut := []rune(text)[:staticExcerptChars]
	return strings.TrimRightFunc(string(cut), pySpace) + "\n... (cut; the whole output is static.out on ci-logs)"
}

// pySpace is what Python's str.strip takes as white space: Unicode's, and the four information separators too.
func pySpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// figures sets the document's measures and cause from the quality tool's own reading. The settings are the installed
// release's; when they cannot be read the figures are null, said once.
func (j Job) figures(d *Document, p Prepared, args quality.LandingArgs) {
	settings, err := quality.Load(j.Env.Release, "")
	if err != nil {
		j.Env.Say(fmt.Sprintf("The run's figures could not be taken (%v).", err))
		return
	}
	var got struct {
		Measures json.RawMessage `json:"measures"`
		Cause    json.RawMessage `json:"cause"`
	}
	if json.Unmarshal([]byte(linear.Encode(settings.Landing(args))), &got) == nil {
		d.Measures, d.Cause = got.Measures, got.Cause
	}
}

// afterPass runs the project's own command after a counted test: it reports and files, and never changes the verdict.
// True when it ended well. It is given the run's facts as LANDING_* variables.
func (j Job) afterPass(ctx context.Context, d Document, p Prepared, leased Leased) bool {
	logFile := quality.SuiteLog(leased.Results)
	env := append(append([]string{}, j.Env.Environ...), "LANDING_RUN_ID="+*d.RunID, "LANDING_PLAN="+d.Plan, "LANDING_BRANCH="+d.Branch,
		"LANDING_TARGET="+d.Target, "LANDING_HEAD="+p.Head, "LANDING_BASE="+p.Base, "LANDING_WORK="+p.Work,
		"LANDING_RESULTS="+leased.Results, "LANDING_LOG="+logFile)
	done := j.Env.Run(ctx, Command{Argv: j.Env.Settings.AfterPass, Dir: j.Env.Release, Env: env, Timeout: seconds(j.Env.Settings.Limits.Command)})
	if done.Err == nil && done.Code == 0 {
		return true
	}
	j.Env.Say(fmt.Sprintf("after_pass did not end well (%s); the verdict stands.", orElse(done.Err, fmt.Sprintf("exit status %d", done.Code))))
	return false
}

// sayRun is the run's cost and the tests named in the result, one line each.
func (j Job) sayRun(d Document) {
	say := j.Env.Say
	if d.CostUSD != nil {
		say(fmt.Sprintf("Cost about $%.3f.", *d.CostUSD))
	}
	for _, line := range []struct {
		words string
		tests []string
	}{{"Accepted as known flaky: ", d.FlakyAccepted}, {"Failed first and passed on the rerun: ", d.RerunPassed},
		{"Failed on the rerun too: ", d.RerunFailed}} {
		if len(line.tests) > 0 {
			say(line.words + strings.Join(line.tests, ", "))
		}
	}
	if words := ExpiredWords(d.FlakyExpired); words != "" {
		say(words)
	}
}
