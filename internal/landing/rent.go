package landing

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

// Rental is what a run on a leased pod is given by whoever runs it.
type Rental struct {
	Deps       lease.Deps // the pool, the clock and the reader of the pod's host; Progress is set here
	KeyFile    string     // the pod login's private key: the lease gives its path to the pod command and its check
	Command    []string   // the pod command up to its spec file, as `landing pod`: the lease adds the spec's path
	Cistore    CistoreSpec
	RunID      string
	LogPrefix  string // the project's place in ci-logs, which the pod's artifacts go under: "." or "" is its root
	VerifyOnly bool   // a whole-suite run: its records go under scheduled/, and the pod ends "verified"
	By         string // who asks the pool: session, daemon or schedule
	StageFile  string // the daemon's landing.json; "": no stage is written
	// Stage, on a box whose job publishes the stages itself, takes each one, the pod command's too; StageFile is then
	// not used.
	Stage StageFunc
	// HostPackage is the Factory release the pod is made to take, where whoever asked names it; nil: DaemonPackage.
	HostPackage *string
	Now         func() time.Time
}

// Leased is a run on a pod, from the lease to the results folder. Report is the lease's own, whatever the end; Outcome and
// Results are set only when the pod steps ran to their end. Close removes the run's folder.
type Leased struct {
	Report  lease.Report
	Outcome Outcome
	Results string
	Close   func()
}

// UnfitStop is true when the run found no pod fit after pods were started and dropped.
func (l Leased) UnfitStop() bool {
	return l.Report.End == lease.EndNoPod && len(l.Report.FailedStarts) > 0
}

// Rent leases a pod, runs the pod command on it and leaves the results in a folder. The pod is released on every end: done,
// a failed command, an interrupt, a lost lease and the cap. An error is a *Stopped, in plain words, and the Leased holds
// what the pool reported (the pods and their cost) all the same.
func (e Env) Rent(ctx context.Context, p Prepared, r Rental) (Leased, error) {
	leased := Leased{Close: func() {}}
	if r.Now == nil {
		r.Now = time.Now
	}
	cap := p.Cap
	price := maxPricePerHour(cap, e.Settings.Limits.PodCap)
	if price <= 0 {
		return leased, stopped("the spend cap $%.2f buys no pod for %d s", cap, e.Settings.Limits.PodCap)
	}
	reading, err := e.Reading()
	if err != nil {
		return leased, stopped("%v", err)
	}
	ready, problem := e.readyLimit()
	if problem != "" {
		e.Say(problem)
	}
	folder, err := os.MkdirTemp(e.Dir, "rent-")
	if err != nil {
		return leased, stopped("the run's folder could not be made: %v", err)
	}
	leased.Close = func() { os.RemoveAll(folder) }
	deployFile, removeKey, err := KeyFile(folder, p.Key)
	if err != nil {
		return leased, stopped("%v", err)
	}
	defer removeKey() // the key is on the pod, and nowhere here, once the run is over

	origin, err := e.originSSH(ctx, p.Work)
	if err != nil {
		return leased, stopped("%v", err)
	}
	script := p.StartScript
	if fixed := strings.ReplaceAll(script, "\r\n", "\n"); fixed != script {
		script = fixed
		e.Say(fmt.Sprintf("Fixed CRLF line endings in %s before leasing.", filepath.Base(e.Settings.StartScript)))
	}
	startName := filepath.Base(e.Settings.StartScript)
	startFile := filepath.Join(folder, startName)
	if err := os.WriteFile(startFile, []byte(script), 0o600); err != nil {
		return leased, stopped("the start script could not be written: %v", err)
	}
	stage, stageFile := NoStage, r.StageFile
	switch {
	case r.Stage != nil:
		stage, stageFile = r.Stage, ""
	case r.StageFile != "":
		stage = NewStageWriter(r.StageFile, r.Now)
	}
	var hostPackage string
	if r.HostPackage != nil {
		hostPackage = *r.HostPackage
	} else {
		hostPackage = e.DaemonPackage()
	}
	kind := "runs"
	if r.VerifyOnly {
		kind = "scheduled"
	}
	spec := Spec{RunID: r.RunID, LogKind: kind, DeployKey: deployFile, StartScript: startFile, StartName: startName, ScopeEnv: ScopeEnv(p.Scope),
		Environment: e.StartEnvironment(p, r, origin), ReadingCommand: reading, Out: folder, StageFile: stageFile, StageLines: r.Stage != nil, Cistore: r.Cistore,
		HostPackage: hostPackage}
	data, _ := json.Marshal(spec)
	specFile := filepath.Join(folder, "spec.json")
	if err := os.WriteFile(specFile, data, 0o600); err != nil {
		return leased, stopped("the spec could not be written: %v", err)
	}

	stage(StageRenting, -1, false)
	cpu, problem := p.Scope.podKind()
	if problem != "" {
		e.Say(problem)
	}
	word := "card"
	if cpu {
		word = "CPU"
	}
	e.Say(fmt.Sprintf("Leasing a %s pod from the pool (at most $%.2f an hour; $%.2f for the run).", word, price, cap))
	say := &lineSay{say: func(line string) {
		if r.Stage == nil || !takeStage(line, r.Stage) {
			e.Say(line)
		}
	}}
	machine, _ := os.Hostname()
	l := e.Settings.Limits
	deps := r.Deps
	deps.Progress = &leaseStages{stage: stage, say: e.Say, maxFailed: l.FailedMax, waited: map[string]bool{}}
	repository, _ := githubapp.RepoFromRemote(origin) // "" for an origin that is not GitHub's
	leased.Report = lease.Run(ctx, deps, lease.Settings{
		Plan: p.Request.Plan, Branch: p.Request.Branch, Run: r.RunID, By: r.By, Machine: machine, For: forWords(p.Request), Repository: repository,
		CPU: cpu, MaxPricePerHour: price, Cards: e.Settings.Cards, ExcludeProviders: e.Settings.ExcludeProviders,
		Ready: ready, Renting: seconds(l.Renting), MaxFailedStarts: l.FailedMax, RemovedBeforeUse: l.Removed, Cap: seconds(l.PodCap),
		Renew: seconds(l.Renew), Poll: seconds(l.Poll), Grace: seconds(l.Grace), MinFreeCPUs: l.MinFreeCPUs, MaxSlowdown: l.MaxSlowdown,
		KeyFile: r.KeyFile, Check: e.Settings.PodCheck, CheckDir: e.Release, CheckEnv: e.Environ, Command: append(append([]string{}, r.Command...), specFile), Stdout: say, Stderr: say,
	})
	if words := LeaseWords(leased.Report, cap); words != "" {
		return leased, &Stopped{Outcome: "stopped", Reason: words}
	}
	if words := unreleasedWords(leased.Report); words != "" { // the run ended well, and its pod may still bill
		e.Say(words)
	}
	raw, err := os.ReadFile(filepath.Join(folder, OutcomeName))
	if err == nil {
		err = json.Unmarshal(raw, &leased.Outcome)
	}
	if err != nil {
		return leased, stopped("the pod steps left no outcome; see the log")
	}
	leased.Results = filepath.Join(folder, "results")
	return leased, nil
}

// DaemonPackage is the Factory package release the daemon runs, which the pods it rents are made to take: the release the
// daemon noted for its copy, never what the copy's .fomo holds, which a candidate under way or refused may have replaced.
// A copy with no note (no updating daemon) gives what its .fomo holds, and "" when it holds none, the pod then taking the
// Factory's range.
func (e Env) DaemonPackage() string { return FactoryRelease(e.Release) }

// FactoryRelease is the Factory release folder holds, as DaemonPackage reads it.
func FactoryRelease(folder string) string {
	if pkg := agentproject.Running(folder); pkg != "" {
		return pkg
	}
	rec, _ := agentproject.Current(folder, false)
	return rec.Package
}

func forWords(r Request) string {
	if r.PR > 0 {
		return fmt.Sprintf("PR #%d", r.PR)
	}
	return r.Branch
}

// lineSay is an io.Writer that says each complete line.
type lineSay struct {
	say func(string)
	buf []byte
}

func (w *lineSay) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := strings.IndexByte(string(w.buf), '\n')
		if i < 0 {
			return len(p), nil
		}
		if line := strings.TrimRight(string(w.buf[:i]), "\r"); line != "" {
			w.say(line)
		}
		w.buf = w.buf[i+1:]
	}
}

// maxPricePerHour is the highest price an hour at which a pod that runs its whole cap costs no more than the spend, in
// whole cents rounded down.
func maxPricePerHour(spend float64, capSeconds int) float64 {
	if capSeconds <= 0 {
		return 0
	}
	return math.Floor(spend*3600/float64(capSeconds)*100+1e-9) / 100
}

// The limits of the pod's ready time that a setting may give, in seconds.
const (
	readyLow  = 30
	readyHigh = 900
)

var wholeNumber = regexp.MustCompile(`^[0-9]+$`)

// readyLimit is how long a pod has to be fit after it began to run: the table's, unless the setting the table names for
// it holds a whole number of seconds in range. problem says why a setting that is set but unusable was not taken.
func (e Env) readyLimit() (limit time.Duration, problem string) {
	limit = seconds(e.Settings.Limits.Ready)
	if e.Settings.ReadyKey == "" {
		return limit, ""
	}
	value, _ := e.lookup(e.Settings.ReadyKey)
	text := strings.TrimSpace(value)
	if text == "" {
		return limit, ""
	}
	if n, err := strconv.Atoi(text); wholeNumber.MatchString(text) && err == nil && n >= readyLow && n <= readyHigh {
		return seconds(n), ""
	}
	return limit, fmt.Sprintf("%s=%s is not a whole number of seconds from %d to %d; using %d.", e.Settings.ReadyKey, text, readyLow, readyHigh, e.Settings.Limits.Ready)
}

// ScopeEnv is the pod's environment for a scope: none for full (the pod runs the suite as it always did), else SCOPE and
// the selected test files in TESTS (an empty list runs no tests).
func ScopeEnv(s Scope) map[string]string {
	if s.Key == Full {
		return map[string]string{}
	}
	return map[string]string{"SCOPE": s.Key, "TESTS": strings.Join(s.Tests, " ")}
}

// StartEnvironment is what the start script is given, apart from HOST (the pod steps add it): the project's own extra
// environment, then the run, the pinned commits and the exit statuses it ends with (EXIT_<OUTCOME>). A project's setting
// never replaces one of these. No secret is in it: the deploy key is copied over SSH.
func (e Env) StartEnvironment(p Prepared, r Rental, originSSH string) map[string]string {
	env := map[string]string{}
	for k, v := range e.Settings.PodEnv {
		env[k] = v
	}
	for _, name := range sortedOutcomes() {
		env["EXIT_"+strings.ToUpper(name)] = strconv.Itoa(ExitCodes[name])
	}
	for k, v := range map[string]string{"BRANCH": p.Request.Branch, "TARGET": p.Request.Target, "RUN_ID": r.RunID, "ORIGIN_SSH": originSSH,
		"LANDING_BOT_NAME": e.Settings.BotName, "LANDING_BOT_EMAIL": e.Settings.BotEmail, "HEAD_SHA": p.Head, "TARGET_SHA": p.Base,
		"RECORD_PATH": RecordPath(r.LogPrefix, r.RunID, r.VerifyOnly)} {
		if v != "" {
			env[k] = v
		}
	}
	if p.Request.AcceptFlaky {
		env["ACCEPT_FLAKY"] = "1"
	}
	if r.VerifyOnly { // older merged trees still need the no-push mode
		env["VERIFY_ONLY"] = "1"
	} else {
		env["MERGE_BY"] = "github"
	}
	return env
}

// RecordPath is where a run's record is on ci-logs: runs/<run id>, or scheduled/<run id> for a whole-suite run, which
// neither the time gate nor the baseline may count, below the project's place (logPrefix) in the log store.
func RecordPath(logPrefix, runID string, verifyOnly bool) string {
	if verifyOnly {
		return path.Join(logPrefix, "scheduled", runID)
	}
	return path.Join(logPrefix, "runs", runID)
}

// RunID names one run on the pod, in ci-logs and on the host: time first, so listings sort.
func RunID(plan, commit string, now time.Time) string {
	return now.Format("20060102-150405") + "-" + plan + "-" + commit[:7]
}

// originSSH is the clone's origin as the deploy key speaks it: https://host/owner/repo.git becomes git@host:owner/repo.git;
// any other form is returned as it is.
func (e Env) originSSH(ctx context.Context, work string) (string, error) {
	code, text := e.git(ctx, work, "remote", "get-url", "origin")
	if code != 0 {
		return "", fmt.Errorf("the clone's origin could not be read: %s", text)
	}
	return sshURL(text), nil
}

var httpsOrigin = regexp.MustCompile(`^https://([^/@]+)/(.+)$`)

func sshURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := httpsOrigin.FindStringSubmatch(raw); m != nil {
		return "git@" + m[1] + ":" + m[2]
	}
	return raw
}
