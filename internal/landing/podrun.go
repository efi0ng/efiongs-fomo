package landing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/podhost"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// What the pod command does on the pod the lease gave it, and where on the pod.
const (
	podOut      = "/work/out"
	podCI       = "/work/ci"
	podScopeEnv = podCI + "/scope.env" // the scope's environment, uploaded: TESTS can name hundreds of files, and a long command line is cut on its way to the pod
	podDeploy   = "/root/.ssh/deploy"
	readingWait = 30 * time.Second // the reading is about 6 s of CPU work
	showEvery   = 250              // passed tests are counted, not listed
	OutcomeName = "outcome.json"
	// Unreadable is outcome.json's result for a result.json that is not valid JSON or no result.
	Unreadable = "unreadable"
)

// Tests move these.
var (
	pollEvery = 5 * time.Second
	lostAfter = 24 // polls in a row that fail (about two minutes) before the connection is given up
)

// Spec is the file the lease's command is given: everything the pod steps need, none of it a secret (the deploy key is a
// path to a private file).
type Spec struct {
	RunID          string            `json:"run_id"`
	LogKind        string            `json:"log_kind"` // runs, or scheduled for a whole-suite run
	DeployKey      string            `json:"deploy_key"`
	StartScript    string            `json:"start_script"`
	StartName      string            `json:"start_name"` // the file's name on the pod
	ScopeEnv       map[string]string `json:"scope_env"`
	Environment    map[string]string `json:"environment"`
	ReadingCommand string            `json:"reading_command"`
	Out            string            `json:"out"`
	StageFile      string            `json:"stage_file,omitempty"`
	StageLines     bool              `json:"stage_lines,omitempty"` // the stages go to the job on stdout, not to a file
	Cistore        CistoreSpec       `json:"cistore"`
	// HostPackage is the Factory package release the daemon runs: the pod is made a Factory host that takes it, as root, before the
	// start script. "" leaves the pod on the Factory's range.
	HostPackage string `json:"host_package,omitempty"`
}

// CistoreSpec is how the pod command reaches ci-logs: the program and its config for this side, the program for the pod.
type CistoreSpec struct {
	Program string   `json:"program"`
	Config  string   `json:"config"`
	Secrets []string `json:"secrets,omitempty"`
	Pod     string   `json:"pod"`
	// TokenDir is set on a box with no bucket key: the store is a JobStore that keeps its tokens there.
	TokenDir string `json:"token_dir,omitempty"`
}

// Store is ci-logs as the spec reaches it.
func (c CistoreSpec) Store() Store {
	store := Cistore{Program: c.Program, Config: c.Config, Secrets: c.Secrets, Run: ExecRunner}
	if c.TokenDir != "" {
		return JobStore{Cistore: store, Dir: c.TokenDir}
	}
	return store
}

// Outcome is outcome.json: what the pod steps found, for the verdict. Code is the pod script's exit status (nil when the
// connection stayed down); Result is the pod's result.json as written, Unreadable (as a JSON string), or null;
// Fitness is the reading of the pod's host, or null; CILogs says in words what went wrong with the logs, or "".
type Outcome struct {
	Code    *int            `json:"code"`
	Result  json.RawMessage `json:"result"`
	Fitness json.RawMessage `json:"fitness"`
	CILogs  string          `json:"ci_logs"`
}

// PodDeps are what the pod steps use from outside, so a test can run them without a program of the project's.
type PodDeps struct {
	Store Store
	Sleep func(ctx context.Context, d time.Duration) error
	Stage StageFunc
	Say   func(string)
}

// Sleep waits d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// plain is a line the console can take: pod output carries no secrets, but not every character prints everywhere.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r > 127 {
			return '?'
		}
		return r
	}, s)
}

func scopeEnvText(env map[string]string) string {
	var b strings.Builder
	for _, name := range sortedKeys(env) {
		b.WriteString("export " + name + "=" + podssh.Quote(env[name]) + "\n")
	}
	return b.String()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// podCommand is the one command that starts the start script, which makes the merged tree and runs its setup and tests,
// and leaves its exit status in podOut/exit. No secret is in it.
func podCommand(spec Spec, environment map[string]string) string {
	var exports []string
	for _, name := range sortedKeys(environment) {
		exports = append(exports, name+"="+podssh.Quote(environment[name]))
	}
	source := ""
	if len(spec.ScopeEnv) > 0 {
		source = ". " + podScopeEnv + "; "
	}
	chain := fmt.Sprintf("%sexport %s; bash %s/%s; echo $? > %s/exit", source, strings.Join(exports, " "), podCI, spec.StartName, podOut)
	return fmt.Sprintf("mkdir -p %s; nohup bash -c %s > %s/pod.log 2>&1 < /dev/null & echo started", podOut, podssh.Quote(chain), podOut)
}

func pollCommand(seen int) string {
	return fmt.Sprintf("code=$(cat %s/exit 2>/dev/null); tail -n +%d %s/pod.log 2>/dev/null; echo; echo \"@@EXIT:$code\"", podOut, seen+1, podOut)
}

// readPoll is the complete new lines of a poll's output, the pod script's exit status (nil while it runs) and the lines seen
// so far. A line still being written is left for the next poll unless the pod has finished.
func readPoll(text string, seen int) (lines []string, code *int, total int) {
	body, tail, _ := cutLast(text, "@@EXIT:")
	body = strings.TrimSuffix(body, "\n") // the newline the poll's own echo added
	tail = strings.TrimSpace(tail)
	complete := strings.HasSuffix(body, "\n")
	if body != "" {
		lines = strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	}
	if tail != "" {
		if n, err := strconv.Atoi(tail); err == nil {
			code = &n
		}
	}
	if len(lines) > 0 && !complete && code == nil {
		lines = lines[:len(lines)-1]
	}
	return lines, code, seen + len(lines)
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return "", s, false
	}
	return s[:i], s[i+len(sep):], true
}

// progress shows the pod's output, counting the passed tests rather than listing each, and moves the stage.
type progress struct {
	say    func(string)
	stage  StageFunc
	passed int
}

func (p *progress) line(line string) {
	if stage, percent, ok := StageOfLine(line); ok {
		p.stage(stage, percent, false)
	}
	switch {
	case strings.Contains(line, " PASSED"):
		p.passed++
		if p.passed%showEvery == 0 {
			p.say(fmt.Sprintf("pod| %d tests passed so far", p.passed))
		}
	case strings.TrimSpace(line) != "":
		p.say("pod| " + plain(strings.TrimRight(line, " \t\r\n")))
	}
}

// follow polls the pod's output until its script has finished. It returns its exit status, or nil when the connection
// stayed down; an interrupt is an error.
func (d PodDeps) follow(ctx context.Context, pod podssh.Pod, show func(string)) (*int, error) {
	seen, failures := 0, 0
	for {
		out, err := pod.Client.Run(ctx, pod.Target, pod.HostKey, pollCommand(seen), nil)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			if failures++; failures >= lostAfter {
				return nil, nil
			}
		} else {
			failures = 0
			var lines []string
			var code *int
			lines, code, seen = readPoll(out, seen)
			for _, line := range lines {
				show(line)
			}
			if code != nil {
				return code, nil
			}
		}
		if err := d.Sleep(ctx, pollEvery); err != nil {
			return nil, err
		}
	}
}

// listResults names what is brought back from the pod's output folder: regular files only, never a link, which could
// point at a key of the pod.
const listResults = "find -P " + podOut + ` -maxdepth 1 -type f \( -name '*.jsonl' -o -name pytest.out -o -name static.out -o -name result.json \) -printf '%f\n' 2>/dev/null || true`

// downloadResults is the run's timing log, output and result from the pod's output folder.
func downloadResults(ctx context.Context, pod podssh.Pod, dest string) error {
	list, err := pod.Client.Run(ctx, pod.Target, pod.HostKey, listResults, nil)
	if err != nil {
		return err
	}
	for _, n := range strings.Fields(list) {
		name := path.Base(n)
		if err := downloadFile(ctx, pod, podOut+"/"+name, filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	return nil
}

// readPodResult is the pod's result text, or Unreadable: the pod may already have gone through with its merge, so this is
// reported as an outcome (with the run and cost), not a crash.
func (d PodDeps) readPodResult(file string) json.RawMessage {
	data, err := os.ReadFile(file)
	if err == nil {
		if problem := ResultProblem(data); problem == "" {
			return bytes.TrimSpace(data)
		} else {
			err = errors.New(problem)
		}
	}
	d.Say(fmt.Sprintf("The pod's result.json could not be read (%v); the landing may have gone through.", err))
	return json.RawMessage(strconv.Quote(Unreadable))
}

// resultAfterLoss is the result after a lost connection: the file the pod's written event vouches for, or the one
// uploaded from here, with the run's other files beside it in got; null when there is none.
func (d PodDeps) resultAfterLoss(ctx context.Context, logs *podLogs, got, back string) json.RawMessage {
	_ = os.MkdirAll(back, 0o755)
	if !logs.afterLoss(ctx, back) {
		return nil
	}
	entries, _ := os.ReadDir(back)
	for _, e := range entries {
		if e.Type().IsRegular() {
			if data, err := os.ReadFile(filepath.Join(back, e.Name())); err == nil {
				_ = os.WriteFile(filepath.Join(got, e.Name()), data, 0o644)
			}
		}
	}
	return d.readPodResult(filepath.Join(got, "result.json"))
}

// pyFloat is a number as the pod's scripts have always been given it ("16.0", not "16").
func pyFloat(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// takeReading is how busy the pod's host is, read again just before the suite starts (the lease read it to judge the
// pod; the suite's workers and the run's result follow this reading): the reading's text and its free CPUs, or nil when
// the pod cannot say.
func takeReading(ctx context.Context, pod podssh.Pod, command string) (map[string]any, string) {
	if command == "" {
		return nil, ""
	}
	cctx, cancel := context.WithTimeout(ctx, readingWait)
	defer cancel()
	out, err := pod.Client.Run(cctx, pod.Target, pod.HostKey, command, nil)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var reading map[string]any
	if err != nil || json.Unmarshal([]byte(lines[len(lines)-1]), &reading) != nil {
		return nil, ""
	}
	free, ok := reading["free"].(float64)
	if !ok {
		return nil, ""
	}
	return reading, pyFloat(free)
}

// startPod copies the deploy key, the start script and the scope to the pod and gives it the job's token.
func (d PodDeps) startPod(ctx context.Context, spec Spec, pod podssh.Pod) (*podLogs, error) {
	if _, err := pod.Client.Run(ctx, pod.Target, pod.HostKey, "mkdir -p /root/.ssh "+podCI, nil); err != nil {
		return nil, err
	}
	hostCommand, hostText, err := podhost.Command("", spec.HostPackage)
	if err != nil {
		return nil, fmt.Errorf("the pod's host file cannot be made: %w", err)
	}
	if _, err := pod.Client.Run(ctx, pod.Target, pod.HostKey, hostCommand, hostText); err != nil {
		return nil, fmt.Errorf("the pod could not be made a Factory host: %w", err)
	}
	key, err := os.ReadFile(spec.DeployKey)
	if err != nil {
		return nil, fmt.Errorf("the deploy key cannot be read: %w", err)
	}
	script, err := os.ReadFile(spec.StartScript)
	if err != nil {
		return nil, fmt.Errorf("the start script cannot be read: %w", err)
	}
	if err := pod.Upload(ctx, podDeploy, key); err != nil {
		return nil, err
	}
	if err := pod.Upload(ctx, podCI+"/"+spec.StartName, script); err != nil {
		return nil, err
	}
	if len(spec.ScopeEnv) > 0 {
		if err := pod.Upload(ctx, podScopeEnv, []byte(scopeEnvText(spec.ScopeEnv))); err != nil {
			return nil, err
		}
	}
	logs := &podLogs{kind: spec.LogKind, runID: spec.RunID, say: d.Say, store: d.Store, pod: pod, podBinary: spec.Cistore.Pod}
	logs.start(ctx) // the job's token and the pod's cistore, to root's folder: never in the command below
	return logs, nil
}

// RunPod is the landing's steps on the pod the lease gave: start it, follow it, bring back its results into spec.Out/results
// and write what happened in outcome.json there. It returns nil once it has run to its end, whatever the pod's own outcome
// was; the lease's report says how the renting went. The deploy key's private half goes to the pod over SSH and nowhere else.
func (d PodDeps) RunPod(ctx context.Context, spec Spec, pod podssh.Pod, provider, card string) error {
	got, back := filepath.Join(spec.Out, "results"), filepath.Join(spec.Out, "back") // what the run keeps; the pod's whole job folder, for the upload from here
	if err := os.MkdirAll(got, 0o755); err != nil {
		return err
	}
	d.Say(fmt.Sprintf("Pod ready (%s: %s); setting up and running.", provider, card))
	logs, err := d.startPod(ctx, spec, pod)
	if err != nil {
		return err
	}
	reading, free := takeReading(ctx, pod, spec.ReadingCommand)
	environment := map[string]string{}
	for k, v := range spec.Environment {
		environment[k] = v
	}
	environment["HOST"] = provider + "-" + card
	var fitness json.RawMessage
	if reading != nil {
		environment["FREE_CPUS"] = free
		fitness, _ = json.Marshal(reading)
		environment["FITNESS"] = string(fitness)
	}
	if _, err := pod.Client.Run(ctx, pod.Target, pod.HostKey, podCommand(spec, environment), nil); err != nil {
		return err
	}
	d.Stage(StageSettingUp, -1, false)
	p := &progress{say: d.Say, stage: d.Stage}
	code, err := d.follow(ctx, pod, p.line)
	if err != nil {
		return err
	}
	var result json.RawMessage
	if code == nil {
		d.Say("The connection to the pod was lost; looking for the run's result on ci-logs.")
		result = d.resultAfterLoss(ctx, logs, got, back)
	} else {
		if err := downloadResults(ctx, pod, got); err == nil {
			if _, statErr := os.Stat(filepath.Join(got, "result.json")); statErr == nil {
				result = d.readPodResult(filepath.Join(got, "result.json"))
			}
		} else {
			d.Say(fmt.Sprintf("Could not copy the results back (%v); trying ci-logs.", err))
			os.Remove(filepath.Join(got, "result.json")) // a failed transfer's partial file is no verdict
			result = d.resultAfterLoss(ctx, logs, got, back)
		}
		logs.atTheEnd(ctx, back) // the pod's own upload, or this one
	}
	return writeOutcome(spec.Out, Outcome{Code: code, Result: result, Fitness: fitness, CILogs: strings.Join(logs.notes, "; ")})
}

func writeOutcome(dir string, o Outcome) error {
	if o.Result == nil {
		o.Result = json.RawMessage("null")
	}
	if o.Fitness == nil {
		o.Fitness = json.RawMessage("null")
	}
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(dir, OutcomeName), data)
}
