package quality

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// The outcomes of a landing run the Factory's landing writes; the project's settings do not rename them.
const (
	OutcomeSuiteRed  = "suite_red"
	OutcomeGateRed   = "gate_red"
	OutcomeStaticRed = "static_red"
	OutcomeSoakRed   = "soak_red"
)

// LandingRed are the outcomes of a landing run that finished and failed.
var LandingRed = []string{OutcomeSuiteRed, OutcomeGateRed, OutcomeStaticRed}

var runID = regexp.MustCompile(`^\d{8}-\S+$`)

// Run is one run's record: runs/<run id>/ for a landing, runs/<soak id>/rNN/ for a repeat of a soak.
type Run struct {
	ID     string
	Folder string // the path under runs/, slash-separated
	Result *linear.Object
	Log    []TestTime // the tests that ran; empty without a timing log
	Out    string     // the suite's (or the static checks') output, read for a run that failed
}

// TestTime is one test's seconds from the timing log.
type TestTime struct {
	ID                    string
	Setup, Call, Teardown float64
}

// Outcome is the result's outcome.
func (r *Run) Outcome() string {
	s, _ := r.Result.Get("outcome").(string)
	return s
}

// Soak reports whether the run is a repeat of a soak, not a landing.
func (r *Run) Soak() bool { return strings.HasPrefix(r.Outcome(), "soak") }

// Date is the run's day (YYYY-MM-DD), from its id.
func (r *Run) Date() string { return dateOf(r.ID) }

// Scope is the landing scope the run was made under; a run from before scopes is "full".
func (r *Run) Scope() string {
	if s, _ := r.Result.Get("scope").(string); s != "" {
		return s
	}
	return "full"
}

func dateOf(id string) string { return id[:4] + "-" + id[4:6] + "-" + id[6:8] }

// ParseResult reads the text of a result.json; it must be an object with a string outcome and a run id.
func ParseResult(text string) (*linear.Object, error) {
	v, err := linear.Decode(strings.NewReader(text))
	if err != nil {
		return nil, err
	}
	result, _ := v.(*linear.Object)
	_, hasOutcome := result.Get("outcome").(string)
	id, _ := result.Get("run_id").(string)
	if result == nil || !hasOutcome || !runID.MatchString(id) {
		return nil, errors.New("not a run result")
	}
	return result, nil
}

// ParseLog reads a timing log's text: the tests that were not skipped. A bad line is an error.
func ParseLog(text string) ([]TestTime, error) {
	log, err := ParseTiming(text)
	if err != nil {
		return nil, err
	}
	var tests []TestTime
	for _, t := range log.Tests {
		if t.Outcome != TestSkipped {
			tests = append(tests, TestTime{ID: t.ID, Setup: t.Setup, Call: t.Call, Teardown: t.Teardown})
		}
	}
	return tests, nil
}

// readText is a file's text as Python's Path.read_text gives it: newlines as \n, undecodable bytes replaced.
func readText(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.ToValidUTF8(string(raw), "�")
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), nil
}

// The suite's timing log and the rerun's, by name, in a run's folder.
const (
	SuiteLogFile = "suite.jsonl"
	RerunLogFile = "rerun.jsonl"
)

// SuiteLog is the suite's timing log in a run's folder: SuiteLogFile, else (a pod from before it) the last log of the
// folder by name that is not the rerun's. "" when there is none. A rerun's log, and a file in a folder below, is never
// the run's: the slow history, the run's figures and the landing all ask this.
func SuiteLog(folder string) string {
	if path := filepath.Join(folder, SuiteLogFile); isFile(path) {
		return path
	}
	logs, _ := filepath.Glob(filepath.Join(folder, "*.jsonl"))
	sort.Strings(logs)
	for i := len(logs) - 1; i >= 0; i-- {
		if filepath.Base(logs[i]) != RerunLogFile && isFile(logs[i]) {
			return logs[i]
		}
	}
	return ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// ResultFolders are the folders under base (the copy's runs folder) that hold a result.json: <id> and a soak's <id>/rNN.
func ResultFolders(base string) []string {
	found := map[string]bool{}
	for _, pattern := range []string{"*/result.json", "*/*/result.json"} {
		paths, _ := filepath.Glob(filepath.Join(base, pattern))
		for _, p := range paths {
			rel, err := filepath.Rel(base, filepath.Dir(p))
			if err == nil {
				found[filepath.ToSlash(rel)] = true
			}
		}
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ReadFolder reads one run's folder under base. The run is nil when its result.json does not parse; skipped has the
// paths of files that did not (a bad timing log leaves Log empty). The suite's output (the static checks' for a run they
// stopped) is read for a red run.
func (s *Settings) ReadFolder(base, name string) (run *Run, skipped []string) {
	folder := filepath.Join(base, filepath.FromSlash(name))
	raw, err := os.ReadFile(filepath.Join(folder, "result.json"))
	if err == nil && !utf8.Valid(raw) {
		err = errors.New("not UTF-8")
	}
	var result *linear.Object
	if err == nil {
		result, err = ParseResult(string(raw))
	}
	if err != nil {
		return nil, []string{"runs/" + name + "/result.json"}
	}
	id, _ := result.Get("run_id").(string)
	run = &Run{ID: id, Folder: name, Result: result}
	if last := SuiteLog(folder); last != "" {
		text, err := readText(last)
		if err == nil {
			run.Log, err = ParseLog(text)
		}
		if err != nil {
			run.Log = nil
			skipped = append(skipped, "runs/"+name+"/"+filepath.Base(last))
		}
	}
	file := ""
	switch run.Outcome() {
	case OutcomeSuiteRed, OutcomeSoakRed:
		file = s.SuiteOutput
	case OutcomeStaticRed:
		file = s.StaticOutput
	}
	if file != "" {
		if text, err := readText(filepath.Join(folder, file)); err == nil {
			run.Out = text
		}
	}
	return run, skipped
}

// LoadRuns reads every run in the copy's runs folder whose day is not after until (YYYY-MM-DD, empty for all), oldest
// first, and the paths of files that did not parse. It fails when the copy has no runs folder.
func (s *Settings) LoadRuns(copy, until string) ([]*Run, []string, error) {
	base := filepath.Join(copy, "runs")
	if info, err := os.Stat(base); err != nil || !info.IsDir() {
		return nil, nil, fmt.Errorf("there is no runs folder in %s", copy)
	}
	var runs []*Run
	var skipped []string
	for _, name := range ResultFolders(base) {
		run, bad := s.ReadFolder(base, name)
		skipped = append(skipped, bad...)
		if run != nil && (until == "" || run.Date() <= until) {
			runs = append(runs, run)
		}
	}
	sort.Strings(skipped)
	return runs, skipped, nil
}

// Job is the part of a jobs/<run id>.json record, or of a landing run's result, that joins a merge to its run.
type Job struct {
	RunID, Outcome, BranchHead string
}

// JobRecords are the readable jobs/*.json records of the copy; a file that cannot be read or is not an object is left out.
func JobRecords(copy string) []Job {
	paths, _ := filepath.Glob(filepath.Join(copy, "jobs", "*.json"))
	sort.Strings(paths)
	var jobs []Job
	for _, p := range paths {
		text, err := readText(p)
		if err != nil {
			continue
		}
		if v, err := linear.Decode(strings.NewReader(text)); err == nil {
			if obj, ok := v.(*linear.Object); ok {
				jobs = append(jobs, JobOf(obj))
			}
		}
	}
	return jobs
}

// JobOf takes a record's fields; one that is not text is empty.
func JobOf(record *linear.Object) Job {
	text := func(key string) string { s, _ := record.Get(key).(string); return s }
	return Job{RunID: text("run_id"), Outcome: text("outcome"), BranchHead: text("branch_head")}
}

// SuccessfulByHead maps each branch head to the newest passing ("tested") run made for it; a failure on that head is a
// separate attempt and never hides it.
func SuccessfulByHead(jobs []Job) map[string]string {
	found := map[string]string{}
	for _, j := range jobs {
		if j.Outcome == "tested" && j.BranchHead != "" && j.RunID != "" && j.RunID > found[j.BranchHead] {
			found[j.BranchHead] = j.RunID
		}
	}
	return found
}

// Load is the pod's 1-minute load at the suite's start and end; a figure the result lacks is nil.
func (r *Run) Load() (start, end *Num) {
	if cpu, ok := r.Result.Get("cpu").(*linear.Object); ok {
		start = numOf(cpu.Get("load"))
	}
	return start, numOf(r.Result.Get("load_end"))
}

// Slowdown is how many times longer the pod's CPU test took on all workers than on one; nil for a run without a reading.
func (r *Run) Slowdown() *Num {
	if fitness, ok := r.Result.Get("fitness").(*linear.Object); ok {
		return numOf(fitness.Get("slowdown"))
	}
	return nil
}
