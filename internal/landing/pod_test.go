package landing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const goodResult = `{"outcome":"tested","suite_rc":0}`

// Claim: a run goes from the lease to the results folder; the pod is released with removal; the deploy key and the job's
// token reach the pod only as the input of an upload, never in a command, an output line, the spec or a file left behind.
func TestARunGoesFromLeaseToResultsFolderAndTheKeyAndTokenReachThePodOnlyAsUploads(t *testing.T) {
	r := newRent(t)
	r.pod.script = []string{"== merged into main", "tests/a.py::t PASSED [ 45%]", "== all done"}
	r.pod.out["result.json"], r.pod.out["pytest.out"] = goodResult, "pytest text"
	l, err := r.rent(context.Background())
	if err != nil {
		t.Fatalf("%v\n%s", err, r.said())
	}
	if l.Report.End != lease.EndDone || l.Report.ExitCode() != 0 || len(r.pool.released()) != 1 || !r.pool.released()[0].Remove {
		t.Fatalf("report %+v, releases %+v", l.Report, r.pool.released())
	}
	if l.Outcome.Code == nil || *l.Outcome.Code != 18 || string(l.Outcome.Result) != goodResult {
		t.Fatalf("outcome %+v (%s)", l.Outcome, l.Outcome.Result)
	}
	if !strings.Contains(string(l.Outcome.Fitness), `"free":16`) { // the pod has no pod-check: the reading puts the pinned one there
		t.Errorf("the pod's reading: %s", l.Outcome.Fitness)
	}
	for _, name := range []string{"result.json", "pytest.out"} {
		if _, err := os.Stat(filepath.Join(l.Results, name)); err != nil {
			t.Errorf("results folder: %v", err)
		}
	}
	var record map[string]any
	data, _ := os.ReadFile(r.landing)
	if err := json.Unmarshal(data, &record); err != nil || record["pr"] != float64(42) || record["head"] != "0123456789abcdef" ||
		record["stage"] != StageFinishing || record["stage_started"] == nil || record["progress"] != nil {
		t.Errorf("landing.json: %s (%v)", data, err)
	}

	uploads := r.pod.uploads()
	if uploads["/root/.ssh/deploy"] != deploySecret || uploads["/root/.ci/job.json"] != tokenSecret {
		t.Errorf("uploads: %q", uploads)
	}
	for _, c := range r.pod.srv.Commands() {
		for _, secret := range []string{deploySecret, tokenSecret} {
			if strings.Contains(c.Line, secret) || strings.Contains(c.Stdin, secret) && !strings.HasSuffix(c.Line, "cat > '/root/.ssh/deploy'") && !strings.HasSuffix(c.Line, "cat > '/root/.ci/job.json'") {
				t.Errorf("a secret is in the command %q (input %q)", c.Line, c.Stdin)
			}
		}
	}
	spec, _ := os.ReadFile(filepath.Join(filepath.Dir(l.Results), "spec.json"))
	said := r.said()
	for what, text := range map[string]string{"output": said, "spec": string(spec)} {
		for _, secret := range []string{deploySecret, tokenSecret, leaseSecret} {
			if strings.Contains(text, secret) {
				t.Errorf("the %s shows a secret: %s", what, secret)
			}
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(l.Results), "deploy-*")); len(left) > 0 {
		t.Errorf("the deploy key file was left: %v", left)
	}
	if !strings.Contains(said, "pod| == merged into main") || !strings.Contains(said, "Leasing a card pod from the pool (at most $1.46 an hour; $0.67 for the run).") {
		t.Errorf("output:\n%s", said)
	}
}

// Claim: the stage words are the Monitor's: a pod's lines and the lease's events give them, and a half-written event waits.
func TestStageWordsComeFromThePodsLinesAndTheLeasesEvents(t *testing.T) {
	for _, c := range []struct {
		line    string
		stage   string
		percent int
	}{{"tests/a.py::t PASSED [ 45%]", StageTesting, 45}, {"x [100%]", StageTesting, 100}, {"[250%]", StageTesting, 100}, {"timing gate: 2 over", StageTimes, -1},
		{"== a merged into main", StageTesting, -1}, {"== other", StageFinishing, -1}, {"plain", "", -1}, {"50% done", "", -1}} {
		stage, percent, _ := StageOfLine(c.line)
		if stage != c.stage || percent != c.percent {
			t.Errorf("%q: %q %d, want %q %d", c.line, stage, percent, c.stage, c.percent)
		}
	}
	var stages, said []string
	s := &leaseStages{stage: func(stage string, _ int, fresh bool) {
		stages = append(stages, stage+map[bool]string{true: " (fresh)"}[fresh])
	},
		say: func(l string) { said = append(said, l) }, maxFailed: 5, waited: map[string]bool{}}
	for _, chunk := range []string{`{"event":"waiting","why":"no card"}` + "\n" + `{"event":"waiting","why":"no card"}` + "\n" + `{"event":"run`,
		`ning","provider":"prov","card":"Card A","price_per_hour":1.5}` + "\n" + `{"event":"dropped","card":"Card A","why":"busy host"}` + "\n" +
			`{"event":"failed_start","provider":"","why":"busy host","failed_starts":1}` + "\n"} {
		s.Write([]byte(chunk))
	}
	wantStages := []string{StageRenting, StageRenting, "waiting for Card A (fresh)", "Card A dropped (busy host); renting next"}
	wantSaid := []string{"No pod yet: no card.", "Renting: prov Card A ($1.50 an hour) is running; checking it.",
		"A pod from the pool was dropped (busy host); failed starts so far: 1 of 5."}
	if !reflect.DeepEqual(stages, wantStages) || !reflect.DeepEqual(said, wantSaid) {
		t.Errorf("stages %q\nsaid %q", stages, said)
	}
}

// Claim: the stage is added to the daemon's record whole (every field kept, replaced by a rename), its time is kept while
// the words stay, an unchanged stage writes nothing, and a run with no record writes none.
func TestTheStageIsAddedToTheDaemonsRecordWholeAndNeverHalfWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "landing.json")
	now := time.Date(2026, 12, 4, 10, 2, 0, 0, time.UTC)
	write := NewStages(func() time.Time { return now }, func(s StageState) bool { return WriteStage(path, s) })
	write(StageTesting, 1, false)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a record was made where the daemon wrote none")
	}
	os.WriteFile(path, []byte(`{"pr": 42, "big": 12345678901234567890, "started": "2026-12-04T10:00:00+00:00"}`), 0o644)
	read := func() map[string]json.RawMessage {
		var m map[string]json.RawMessage
		data, _ := os.ReadFile(path)
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("the record is not whole: %q", data)
		}
		return m
	}
	stop := make(chan struct{})
	broken := make(chan string, 1)
	go func() { // a reader at any moment
		for {
			select {
			case <-stop:
				return
			default:
				if data, err := os.ReadFile(path); err == nil && !json.Valid(data) {
					select {
					case broken <- string(data):
					default:
					}
				}
			}
		}
	}()
	write(StageTesting, 10, false)
	first := string(read()["stage_started"])
	now = now.Add(time.Minute)
	write(StageTesting, 20, false) // the percent moves, the words stay
	write(StageTesting, 20, false)
	m := read()
	if string(m["stage_started"]) != first || string(m["progress"]) != "20" || string(m["big"]) != "12345678901234567890" || string(m["pr"]) != "42" {
		t.Errorf("record: %v", m)
	}
	write(StageFinishing, -1, false)
	m = read()
	if string(m["stage"]) != `"finishing up"` || m["progress"] != nil || string(m["stage_started"]) == first {
		t.Errorf("record: %v", m)
	}
	started := string(m["stage_started"])
	now = now.Add(time.Minute)
	write(StageFinishing, -1, true) // the same words for a new pod begin again
	if string(read()["stage_started"]) == started || first != `"2026-12-04T10:02:00.000000+00:00"` {
		t.Errorf("fresh words kept their time (%s), first %s", started, first)
	}
	close(stop)
	select {
	case text := <-broken:
		t.Errorf("a reader saw a half-written record: %q", text)
	default:
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*.tmp")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// Claim: a poll's output gives its complete lines and the script's exit status; a line still being written waits.
func TestAPollGivesItsCompleteLinesAndTheExitStatus(t *testing.T) {
	three := 3
	for _, c := range []struct {
		text  string
		lines []string
		code  *int
	}{{"a\nb\n\n@@EXIT:\n", []string{"a", "b"}, nil}, {"a\nb\n@@EXIT:\n", []string{"a"}, nil}, {"a\nb\n@@EXIT:3\n", []string{"a", "b"}, &three},
		{"\n@@EXIT:\n", nil, nil}, {"\n@@EXIT:3\n", nil, &three}} {
		lines, code, total := readPoll(c.text, 10)
		if !reflect.DeepEqual(lines, c.lines) || !reflect.DeepEqual(code, c.code) || total != 10+len(c.lines) {
			t.Errorf("%q: %q %v %d", c.text, lines, code, total)
		}
	}
}

// Claim: after a lost connection only the result the pod's written event vouches for (by its hash) or the one uploaded from
// here counts; a result that is only stored in ci-logs, or whose hash is not the event's, is none.
func TestAfterALostConnectionTheResultIsTheEventsOrOurOwnUploadAndNothingElse(t *testing.T) {
	const result = `{"outcome":"landed"}`
	for _, c := range []struct {
		name     string
		token    bool
		event    string // the hash the written event names; "" none
		stored   bool
		podFiles bool
		accepted bool
	}{{"the event's hash", true, hashOf(result), true, false, true},
		{"an event for other bytes", true, hashOf("other"), true, false, false},
		{"no event, the bytes only stored", true, "", true, false, false},
		{"no token, our own upload", false, "", false, true, true},
		{"no event and the pod gone", true, "", false, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			pod, store := newFakePod(t), newFakeStore()
			logs := &podLogs{kind: "runs", runID: "r1", say: func(string) {}, store: store, pod: pod.pod, hasToken: c.token}
			key := "runs/r1/result.json"
			if c.stored {
				store.objects[key], store.objects["runs/r1/pytest.out"] = result, "p"
			}
			if c.event != "" {
				store.events[key] = c.event
			}
			if c.podFiles {
				pod.jobFiles["result.json"] = [2]string{"f", result}
			} else {
				pod.srv.Close()
			}
			folder := t.TempDir()
			if got := logs.afterLoss(context.Background(), folder); got != c.accepted {
				t.Fatalf("accepted %v, want %v (%v)", got, c.accepted, store.calls)
			}
			data, err := os.ReadFile(filepath.Join(folder, "result.json"))
			if c.accepted && string(data) != result || !c.accepted && err == nil {
				t.Errorf("result file: %q %v", data, err)
			}
			if waited := strings.Contains(strings.Join(store.calls, "|"), "written runs/r1/result.json 600"); waited != c.token {
				t.Errorf("waited for the event: %v, with a token: %v", waited, c.token)
			}
		})
	}
}

// Claim: a connection lost while the script runs ends the follow with no exit status, and the result is the event-vouched
// file when there is one and none otherwise.
func TestALostConnectionIsFollowedByTheVouchedResultOrNone(t *testing.T) {
	for _, vouched := range []bool{true, false} {
		s := newSteps(t)
		s.pod.loseAfterStart, s.pod.exitAfter = true, 0
		key := "runs/" + s.spec.RunID + "/result.json"
		s.store.objects[key] = goodResult
		if vouched {
			s.store.events[key] = hashOf(goodResult)
		}
		if err := s.run(context.Background()); err != nil {
			t.Fatal(err)
		}
		o := s.outcome()
		if o.Code != nil || (string(o.Result) == goodResult) != vouched || !vouched && string(o.Result) != "null" {
			t.Errorf("vouched %v: outcome %+v (%s)", vouched, o, o.Result)
		}
	}
}

// Claim: a lost connection ends the run as `done` with no exit status and no result, the pod released.
func TestALostConnectionThroughTheLeaseEndsWithNoResultAndTheReleasedPod(t *testing.T) {
	r := newRent(t)
	r.pod.loseAfterStart, r.pod.exitAfter = true, 0
	none := filepath.Join(t.TempDir(), "no-token")
	os.WriteFile(none, nil, 0o644)
	t.Setenv("FAKE_NO_TOKEN", none)
	l, err := r.rent(context.Background())
	if err != nil {
		t.Fatalf("%v\n%s", err, r.said())
	}
	if l.Outcome.Code != nil || string(l.Outcome.Result) != "null" || !strings.Contains(l.Outcome.CILogs, "no job token") || !strings.Contains(l.Outcome.CILogs, "could not be uploaded") {
		t.Errorf("outcome %+v (%s)", l.Outcome, l.Outcome.Result)
	}
	if rel := r.pool.released(); l.Report.End != lease.EndDone || len(rel) != 1 || !rel[0].Remove {
		t.Errorf("report %+v, releases %+v", l.Report, rel)
	}
}

// Claim: the copy back refuses links, names with .., odd names and a job folder that is itself a link; a result whose
// transfer broke off is no verdict.
func TestTheCopyBackRefusesLinksAndPathsOutsideAndABrokenResultIsNoVerdict(t *testing.T) {
	s := newSteps(t)
	s.store.tokenErr = errors.New("no token in a test")
	s.pod.out["result.json"] = goodResult
	s.pod.jobFiles = map[string][2]string{"pytest.out": {"f", "p"}, "result.json": {"f", `{"outcome":"landed"}`}, "rerun/pytest-rerun.out": {"f", "r"},
		"deploy": {"l", deploySecret}, "../escape": {"f", "x"}, "a b": {"f", "y"}}
	if err := s.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range s.store.put {
		names = append(names, name)
	}
	if len(names) != 3 || s.store.put["pytest.out"] != "p" || s.store.put["rerun/pytest-rerun.out"] != "r" || s.store.putAt != "runs/"+s.spec.RunID {
		t.Errorf("uploaded %v at %q", s.store.put, s.store.putAt)
	}
	refused := 0
	for _, line := range s.said {
		if strings.Contains(line, "is not a plain file inside it") {
			refused++
		}
		if strings.Contains(line, deploySecret) {
			t.Errorf("the link's content was shown: %q", line)
		}
	}
	guarded := false
	for _, c := range s.pod.srv.Commands() {
		guarded = guarded || strings.Contains(c.Line, `[ "$(readlink -f /work/job-logs)" = /work/job-logs ] && find -P /work/job-logs`)
	}
	o := s.outcome()
	if refused != 3 || !guarded || o.Code == nil || *o.Code != 18 || len(s.said) == 0 {
		t.Errorf("refused %d, guarded %v, outcome %+v", refused, guarded, o)
	}

	broken := newSteps(t) // the transfer of result.json breaks off, and ci-logs has none: the partial file is no verdict
	broken.store.tokenErr = errors.New("no token in a test")
	broken.pod.out["result.json"], broken.pod.catFails["result.json"] = goodResult, true
	if err := broken.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	o = broken.outcome()
	if _, err := os.Stat(filepath.Join(broken.spec.Out, "results", "result.json")); err == nil || o.Code == nil || *o.Code != 18 || string(o.Result) != "null" {
		t.Errorf("a broken transfer: outcome %+v (%s), file %v", o, o.Result, err)
	}
}

// Claim: a failed token or a failed upload leaves the outcome and the exit status as they were, in one line each, and puts
// no value in the notes.
func TestAFailedTokenOrUploadLeavesTheOutcomeAndTheExitStatusAsTheyWere(t *testing.T) {
	s := newSteps(t)
	s.store.tokenErr, s.store.putErr = errors.New("cistore token failed (exit 1): the broker refused"), errors.New("cistore put-dir failed (exit 1): the key is refused")
	s.pod.out["result.json"] = goodResult
	s.pod.jobFiles = map[string][2]string{"result.json": {"f", goodResult}}
	if err := s.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	o, said := s.outcome(), strings.Join(s.said, "\n")
	if o.Code == nil || *o.Code != 18 || string(o.Result) != goodResult {
		t.Errorf("outcome %+v (%s)", o, o.Result)
	}
	if strings.Count(said, "No job token (") != 1 || strings.Count(said, "could not be uploaded to ci-logs from here") != 1 || !strings.Contains(o.CILogs, "the broker refused") ||
		!strings.Contains(o.CILogs, "the key is refused") || strings.Contains(o.CILogs+said, tokenSecret) {
		t.Errorf("notes %q\n%s", o.CILogs, said)
	}
}

// Claim: an interrupt releases the pod with removal first, and only then does the pod command have its grace to end.
func TestAnInterruptReleasesThePodFirstAndThenTheCommandHasItsGrace(t *testing.T) {
	r := newRent(t)
	r.pod.exitAfter = 0 // the script never finishes
	ctx, interrupt := context.WithCancel(context.Background())
	var releasedAt time.Time
	pollsAtRelease := -1
	r.pool.onRelease = func() { releasedAt, pollsAtRelease = time.Now(), r.pod.pollCount() }
	var l Leased
	var err error
	done := make(chan struct{})
	go func() { l, err = r.env.Rent(ctx, r.prep, r.rental); close(done) }()
	waitFor(t, "the pod command following the pod", func() bool { return r.pod.pollCount() >= 3 })
	stoppedAt := time.Now()
	interrupt()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not end")
	}
	t.Cleanup(l.Close)
	var stopped *Stopped
	if !errors.As(err, &stopped) || stopped.Outcome != "stopped" || stopped.Reason != "The landing was stopped and its pod released." {
		t.Fatalf("error %v", err)
	}
	if rel := r.pool.released(); l.Report.End != lease.EndStopped || len(rel) != 1 || !rel[0].Remove {
		t.Fatalf("report %+v, releases %+v", l.Report, rel)
	}
	if lag := releasedAt.Sub(stoppedAt); lag > time.Second {
		t.Errorf("the pod was released %s after the interrupt", lag)
	}
	if after := r.pod.pollCount() - pollsAtRelease; after < 5 {
		t.Errorf("the pod command made %d polls after the release: it had no grace", after)
	}
	if took := time.Since(stoppedAt); took > 5*time.Second {
		t.Errorf("ending took %s", took)
	}
}

// Claim: a refused pool, and pods that never become fit, each end `stopped` with the lease's words and cost, never a pod
// left and never a pod command run.
func TestNoPodAndPodsThatNeverBecomeFitEndStoppedWithTheirWordsAndCost(t *testing.T) {
	refused := newRent(t) // the pool answers no pod
	refused.pool.script = nil
	l, err := refused.rent(context.Background())
	var stopped *Stopped
	if !errors.As(err, &stopped) || stopped.Outcome != "stopped" || !strings.HasPrefix(stopped.Reason, "No pod was leased: ") || !strings.Contains(stopped.Reason, "no pod within 60 s") ||
		l.Report.TotalUSD != 0 || len(refused.pool.released()) != 0 || len(refused.pod.srv.Commands()) != 0 {
		t.Errorf("refused: %v, report %+v", err, l.Report)
	}

	unfit := newRent(t) // two pods that do not answer in their time
	unfit.pool.script = []pool.Reply{unfit.pod.grant(), unfit.pod.grant()}
	unfit.rental.Deps.Reader = func(context.Context, pool.PodAccess) (lease.Reading, error) {
		<-unfit.rental.Deps.Clock.After(10 * time.Minute)
		return lease.Reading{}, errors.New("connection refused")
	}
	l, err = unfit.rent(context.Background())
	want := "No pod was leased: 2 starts failed. 2 starts failed (prov 2), $0.50."
	if !errors.As(err, &stopped) || stopped.Outcome != "stopped" || stopped.Reason != want || l.Report.TotalUSD != 0.5 || !l.UnfitStop() {
		t.Errorf("unfit: %v, report %+v", err, l.Report)
	}
	rel := unfit.pool.released()
	if len(rel) != 2 || !rel[0].Remove || !rel[1].Remove || len(unfit.pod.srv.Commands()) != 0 {
		t.Errorf("releases %+v, commands %v", rel, unfit.pod.srv.Commands())
	}
}

// Claim: each end of the lease has today's words, with the failed starts and a pod not confirmed released said whatever the end.
func TestEachEndOfTheLeaseHasItsWords(t *testing.T) {
	exit := func(n int) *int { return &n }
	stuck := []lease.PodReport{{Ended: "cap", ReleaseError: "the pool did not answer"}}
	for _, c := range []struct {
		report lease.Report
		want   string
	}{{lease.Report{End: lease.EndNoPod, Reason: "renting went on for 15m0s without a fit pod"}, "No pod was leased: renting went on for 15m0s without a fit pod."},
		{lease.Report{End: lease.EndCap}, "Stopped at the spend cap ($0.67): the pod was removed before the run was done."},
		{lease.Report{End: lease.EndCap, Pods: stuck}, "Stopped at the spend cap ($0.67): the pod was ended before the run was done. A pod was not confirmed released (the pool did not answer): look with `pod-pool list --provider`."},
		{lease.Report{End: lease.EndStopped}, "The landing was stopped and its pod released."},
		{lease.Report{End: lease.EndStopped, Reason: "the lease could not be renewed (refused)"}, "The landing was stopped and its pod released (the lease could not be renewed (refused))."},
		{lease.Report{End: lease.EndError, Reason: "the key file cannot be read"}, "The pod pool could not be used: the key file cannot be read."},
		{lease.Report{End: lease.EndDone, CommandExit: exit(1), Reason: "COMMAND could not be started: no such file"}, "The pod steps failed (COMMAND could not be started: no such file); see the log."},
		{lease.Report{End: lease.EndDone, CommandExit: exit(3)}, "The pod steps failed (exit status 3); see the log."},
		{lease.Report{End: lease.EndDone, CommandExit: exit(0)}, ""}} {
		if got := LeaseWords(c.report, 0.67); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.report, got, c.want)
		}
	}
}

// Claim: only a written event proves where a result came from: a stored header, an event with no hash and a wait that
// timed out are no provenance; the token request names no secrets file.
func TestOnlyAnEventAnswerOfCistoreWaitIsProvenance(t *testing.T) {
	var argv [][]string
	answer := Result{}
	c := Cistore{Program: "cistore", Config: "cfg", Secrets: []string{"s1"}, Run: func(_ context.Context, cmd Command) Result { argv = append(argv, cmd.Argv); return answer }}
	for _, a := range []struct {
		answer Result
		sha    string
		fails  bool
	}{{Result{Stdout: "event abc\n"}, "abc", false}, {Result{Stdout: "stored abc\n"}, "", false}, {Result{Stdout: "event -\n"}, "", false},
		{Result{Code: 1, Stdout: "event abc\n"}, "", false}, {Result{Code: 2, Stderr: "usage"}, "", true}, {Result{Code: -1, Err: errors.New("no program")}, "", true}} {
		answer = a.answer
		sha, err := c.Written(context.Background(), "runs/r/result.json", 30)
		if sha != a.sha || (err != nil) != a.fails {
			t.Errorf("%+v: %q %v", a.answer, sha, err)
		}
	}
	if got := strings.Join(argv[0], " "); got != "cistore wait ci-logs/runs/r/result.json --timeout 30 --config cfg --secrets-file s1" {
		t.Errorf("wait: %s", got)
	}
	answer = Result{}
	argv = nil
	if err := c.Token(context.Background(), "runs", "r", "/tmp/t"); err != nil || strings.Join(argv[0], " ") != "cistore token --kind runs --job r --out /tmp/t --config cfg" {
		t.Errorf("token: %v %v", err, argv)
	}
}

// Claim: the start script is given the run, the pinned commits and the outcomes' exit statuses, a project's own setting
// never replaces one of them, and the limits the lease is given come out of the table and the cap.
func TestTheStartEnvironmentTheLimitsAndTheOriginAreWhatTheJobDecides(t *testing.T) {
	e := Env{Settings: Settings{BotName: "The Bot", BotEmail: "bot@example.invalid", PodEnv: map[string]string{"RUN_ID": "mine", "EXTRA": "1"}, ReadyKey: "READY_S", Limits: Limits{Ready: 300}},
		Environ: []string{"READY_S=120"}}
	p := Prepared{Request: Request{Branch: "wip/x", Target: "main", AcceptFlaky: true}, Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40)}
	env := e.StartEnvironment(p, Rental{RunID: "r1"}, "git@example.invalid:o/r.git")
	want := map[string]string{"BRANCH": "wip/x", "TARGET": "main", "RUN_ID": "r1", "EXTRA": "1", "ORIGIN_SSH": "git@example.invalid:o/r.git", "HEAD_SHA": p.Head, "TARGET_SHA": p.Base,
		"LANDING_BOT_NAME": "The Bot", "RECORD_PATH": "runs/r1", "MERGE_BY": "github", "ACCEPT_FLAKY": "1", "EXIT_TESTED": "18", "EXIT_LANDED": "0", "EXIT_SETUP_FAILED": "20"}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	whole := e.StartEnvironment(p, Rental{RunID: "r1", VerifyOnly: true}, "")
	if whole["VERIFY_ONLY"] != "1" || whole["MERGE_BY"] != "" || whole["RECORD_PATH"] != "scheduled/r1" || whole["ORIGIN_SSH"] != "" {
		t.Errorf("a whole-suite run: %v", whole)
	}
	if got := maxPricePerHour(0.67, 1652); got != 1.46 {
		t.Errorf("max price %v", got)
	}
	for value, want := range map[string]time.Duration{"": 300, "120": 120, "30": 30, "900": 900, "29": 300, "901": 300, "2m": 300, "-5": 300} {
		e.Environ = []string{"READY_S=" + value}
		got, problem := e.readyLimit()
		if got != want*time.Second || (problem != "") != (value != "" && want == 300) {
			t.Errorf("ready %q: %v %q", value, got, problem)
		}
	}
	for in, want := range map[string]string{"https://example.invalid/o/r.git": "git@example.invalid:o/r.git", "git@example.invalid:o/r.git": "git@example.invalid:o/r.git",
		"https://user@example.invalid/o/r.git": "https://user@example.invalid/o/r.git"} {
		if got := sshURL(in); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	if !reflect.DeepEqual(ScopeEnv(Scope{Key: Full}), map[string]string{}) ||
		!reflect.DeepEqual(ScopeEnv(Scope{Key: TestsOnly, Tests: []string{"a", "b"}}), map[string]string{"SCOPE": "tests-only", "TESTS": "a b"}) ||
		!reflect.DeepEqual(ScopeEnv(Scope{Key: StaticOnly}), map[string]string{"SCOPE": "static-only", "TESTS": ""}) {
		t.Error("scope environment or reading")
	}
}

// Claim: a result counts as a result only when it is an object with a known outcome and the types the verdict reads.
func TestAResultNeedsAKnownOutcomeAndTheTypesTheVerdictReads(t *testing.T) {
	for text, problem := range map[string]string{`{"outcome":"landed"}`: "", `{"outcome":"tested","suite_rc":0,"failed_tests":["a"],"commit":"c"}`: "",
		`[1]`: "it is not an object", `null`: "it is not an object", `{"outcome":"unknown"}`: "it has no known outcome", `{}`: "it has no known outcome",
		`{"outcome":"landed","suite_rc":null}`: "suite_rc is not an integer", `{"outcome":"landed","gate_rc":1.5}`: "gate_rc is not an integer",
		`{"outcome":"landed","failed_tests":"a"}`: "failed_tests is not a list of test ids", `{"outcome":"landed","rerun_passed":null}`: "rerun_passed is not a list of test ids",
		`{"outcome":"landed","commit":1}`: "commit is not text", `{"outcome":"landed","rerun_passed":["a"],"rerun_failed":["a"]}`: "a test is named as both passed and failed on the rerun"} {
		if got := ResultProblem([]byte(text)); got != problem {
			t.Errorf("%s: %q, want %q", text, got, problem)
		}
	}
	if ResultProblem([]byte("{")) == "" {
		t.Error("broken JSON is a result")
	}
}

// Claim: the pod asked for is the scope's: a CPU pod for "cpu", a card pod for "gpu" or no word, and a card pod with the
// word said for any other; a card pod the pool gives for "cpu" is said.
func TestTheScopesPodIsTheOneAskedForAndAnUnknownWordIsSaid(t *testing.T) {
	const card = "Leasing a card pod from the pool (at most $1.46 an hour; $0.67 for the run)."
	for _, c := range []struct {
		word string
		cpu  bool
		said []string
	}{
		{"", false, []string{card}},
		{PodGPU, false, []string{card}},
		{PodCPU, true, []string{"Leasing a CPU pod from the pool (at most $1.46 an hour; $0.67 for the run)."}},
		{"tpu", false, []string{`The scope's pod "tpu" is not gpu or cpu; renting a card pod.`, card}},
	} {
		r := newRent(t)
		r.prep.Scope.Pod = c.word
		r.pool.script = nil // no pod: only what is asked and said is read
		_, _ = r.rent(context.Background())
		asked := r.pool.asked()
		if len(asked) == 0 || asked[0].CPU != c.cpu || !slices.Equal(r.lines[:len(c.said)], c.said) {
			t.Errorf("%q: asked %+v, said %q", c.word, asked, r.said())
		}
	}

	r := newRent(t) // the grant is a card pod
	r.prep.Scope.Pod = PodCPU
	// The clone's origin names the repository the pod is asked for; this grant does not name it, which is said and no stop.
	r.env.Git = func(context.Context, string, ...string) (int, string) { return 0, "https://github.com/acme/widget.git" }
	if _, err := r.rent(context.Background()); err != nil || !strings.Contains(r.said(), "\nNo CPU pod: the pool rents none for this request; using a card pod.\n") {
		t.Errorf("%v: said %q", err, r.said())
	}
	if asked := r.pool.asked(); asked[0].Repository != "acme/widget" || strings.Count(r.said(), "the pod has the pool's default image") != 1 {
		t.Errorf("asked %+v, said %q", asked, r.said())
	}
}
