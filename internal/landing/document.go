package landing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

// Exit statuses of the job beyond the pod outcomes' (ExitCodes): a run that stopped before or instead of a test, and
// the statuses an older job gave. Nothing here produces ExitSlowTestsNotFiled; a reader of old records still meets it.
const (
	ExitOK                 = 0
	ExitStopped            = 1
	ExitUsage              = 2
	ExitSlowTestsNotFiled  = 30
	ResultPrefix           = "result: "
	jobRecordsPrefix       = "jobs"
	scheduledRecordsPrefix = "scheduled"
)

// ExitStatus is the job's exit status for the outcome it reports: a counted test 0, a pod outcome its own status, and
// anything else (stopped, result_unreadable, unconfirmed, unknown) 1. verified, which ends a whole-suite run, is 0 too;
// landed (a by-hand merge this job does not make) is 0 where an older record has it.
func ExitStatus(outcome string) int {
	switch outcome {
	case "tested", "verified", "landed":
		return ExitOK
	}
	if code, ok := ExitCodes[outcome]; ok {
		return code
	}
	return ExitStopped
}

// Document is the result of one run: the job's question, then what happened (a field not known is null). The daemon
// reads it from <job id>.json, the PR comment from the last stdout line, and ci-logs keeps it as the job's record. Its
// keys and their order are those the Python job wrote.
type Document struct {
	Outcome     string `json:"outcome"`
	ExitStatus  int    `json:"exit_status"`
	Message     string `json:"message"`
	Plan        string `json:"plan"`
	Branch      string `json:"branch"`
	Target      string `json:"target"`
	Kind        string `json:"kind"`
	AcceptFlaky bool   `json:"accept_flaky"`
	VerifyOnly  bool   `json:"verify_only"`
	Scheduled   bool   `json:"scheduled"`
	StartedUTC  string `json:"started_utc"`

	RunID          *string         `json:"run_id"`
	BranchHead     *string         `json:"branch_head"`
	Commit         *string         `json:"commit"`
	Tree           json.RawMessage `json:"tree"` // as the pod wrote it: no check is made of its type here
	Base           json.RawMessage `json:"base"`
	CostUSD        *Dollars        `json:"cost_usd"`
	SlowTestsFiled *bool           `json:"slow_tests_filed"`
	Measures       json.RawMessage `json:"measures"`
	Cause          json.RawMessage `json:"cause"`
	StaticFindings *string         `json:"static_findings"`
	RerunRC        *int            `json:"rerun_rc"`
	RerunS         json.RawMessage `json:"rerun_s"`
	Pod            json.RawMessage `json:"pod"`
	ResultRead     *bool           `json:"result_read"`
	Fitness        json.RawMessage `json:"fitness"`
	UnfitStop      *bool           `json:"unfit_stop"`
	Scope          *string         `json:"scope"`
	SelectedTests  []string        `json:"selected_tests"`
	ScopeUncovered *string         `json:"scope_uncovered"`
	ScopeNote      *string         `json:"scope_note"`
	CILogs         *string         `json:"ci_logs"`

	FailedTests   []string            `json:"failed_tests"`
	FlakyAccepted []string            `json:"flaky_accepted"`
	FlakyExpired  json.RawMessage     `json:"flaky_expired"`
	RerunPassed   []string            `json:"rerun_passed"`
	RerunFailed   []string            `json:"rerun_failed"`
	FailedStarts  []lease.FailedStart `json:"failed_starts"`
	Pods          []lease.PodReport   `json:"pods"`
}

// NewDocument is the question a run was asked, with every answer still unknown.
func NewDocument(plan, branch, target string, acceptFlaky, verifyOnly, scheduled bool, started string) Document {
	return Document{Outcome: "stopped", ExitStatus: ExitStopped, Plan: plan, Branch: branch, Target: target, Kind: "pod",
		AcceptFlaky: acceptFlaky, VerifyOnly: verifyOnly, Scheduled: scheduled, StartedUTC: started,
		Measures: json.RawMessage("null"), Cause: json.RawMessage("null"), Fitness: json.RawMessage("null"), FlakyExpired: json.RawMessage("[]"),
		FailedTests: []string{}, FlakyAccepted: []string{}, RerunPassed: []string{}, RerunFailed: []string{},
		FailedStarts: []lease.FailedStart{}, Pods: []lease.PodReport{}}
}

// Finish sets the outcome and the exit status that goes with it.
func (d *Document) Finish(outcome, message string) {
	d.Outcome, d.Message, d.ExitStatus = outcome, message, ExitStatus(outcome)
}

func ptr[T any](v T) *T { return &v }

// text is a string as a JSON value.
func text(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// Dollars is an amount rounded to the cent's tenth as the Python job rounded it (the decimal text of the figure, half
// to even) and written as a decimal always: 1.0, never 1.
type Dollars float64

// RoundDollars is the amount to 3 decimals.
func RoundDollars(usd float64) Dollars {
	n, _ := strconv.ParseFloat(strconv.FormatFloat(usd, 'f', 3, 64), 64)
	return Dollars(n)
}

func (d Dollars) MarshalJSON() ([]byte, error) {
	b := strconv.AppendFloat(nil, float64(d), 'f', -1, 64)
	if !bytes.ContainsRune(b, '.') {
		b = append(b, '.', '0')
	}
	return b, nil
}

// Line is the document as the last line of the job's output.
func (d Document) Line() string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(d)
	return ResultPrefix + string(bytes.TrimRight(b.Bytes(), "\n"))
}

// Indented is the document as the file the daemon reads and ci-logs keeps.
func (d Document) Indented() []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(d)
	return b.Bytes()
}

// RecordKey is where the job's own record is on ci-logs, in the project's place there (logPrefix, "." or "" for the
// root of the log store): scheduled/<run id>/job.json for a whole-suite run, which the time gate and the quality
// baseline must not count, else jobs/<run id>.json.
func RecordKey(logPrefix, runID string, verifyOnly bool) string {
	if verifyOnly {
		return path.Join(logPrefix, scheduledRecordsPrefix, runID, "job.json")
	}
	return path.Join(logPrefix, jobRecordsPrefix, runID+".json")
}

// Save puts the document in ci-logs when the run got a run id. A failed save is one line and nothing else: it never
// changes the outcome or the exit status.
func (d Document) Save(ctx context.Context, store Store, logPrefix, folder string, say func(string)) {
	if d.RunID == nil || store == nil {
		return
	}
	if err := d.SaveAt(ctx, store, folder, RecordKey(logPrefix, *d.RunID, d.VerifyOnly)); err != nil {
		say(fmt.Sprintf("the job record could not be written to ci-logs: %v", err))
	}
}

// SaveAt puts the document at key, through the one call the store has for a folder: a folder of its own, made in
// folder, holding the one file.
func (d Document) SaveAt(ctx context.Context, store Store, folder, key string) error {
	prefix, name := path.Dir(key), path.Base(key)
	tmp, err := os.MkdirTemp(folder, "record-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, name), d.Indented(), 0o644); err != nil {
		return err
	}
	return store.PutDir(ctx, prefix, tmp)
}
