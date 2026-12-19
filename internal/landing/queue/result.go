// Package queue holds the landing daemon's decisions as plain functions on plain data: who may land, what comes
// next, when a test is tried again, the status and the comment a result gets, and the pull request watch. Nothing here
// calls GitHub, git or the job service, so a test (or a comparison of two builds) feeds it made-up pull requests and
// statuses. Every project fact is a setting (Facts).
package queue

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/lease"
)

// Outcomes of a job that is a failure of the branch, not of the test machinery.
var failures = map[string]string{"merge_conflict": "Merge conflict", "static_red": "Static checks failed", "suite_red": "Tests failed", "gate_red": "Test gate failed"}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Result is a job's result document as the daemon and the comment read it: what the job wrote, with the daemon's own
// fields (Release, ApprovedHead, TestStatus) added. A field the job did not write is nil or empty.
type Result struct {
	Outcome    string  `json:"outcome"`
	ExitStatus *int    `json:"exit_status"`
	Message    string  `json:"message"`
	Target     string  `json:"target"`
	Kind       string  `json:"kind"`
	RunID      *string `json:"run_id"`
	BranchHead *string `json:"branch_head"`
	Base       *string `json:"base"`
	Commit     *string `json:"commit"`
	CostUSD    *Cost   `json:"cost_usd"`
	ResultRead *bool   `json:"result_read"`
	// Tree is as the pod wrote it: only a commit-id text counts.
	Tree json.RawMessage `json:"tree"`

	Scope          *string  `json:"scope"`
	ScopeNote      *string  `json:"scope_note"`
	ScopeUncovered *string  `json:"scope_uncovered"`
	SelectedTests  []string `json:"selected_tests"`

	// Measures is present (even null) when the job measured; Cause is [name, why] of a red, else null.
	Measures json.RawMessage `json:"measures"`
	Cause    []string        `json:"cause"`

	Pod          *PodReading         `json:"pod"`
	Fitness      *Fitness            `json:"fitness"`
	UnfitStop    *bool               `json:"unfit_stop"`
	Pods         []lease.PodReport   `json:"pods"`
	FailedStarts []lease.FailedStart `json:"failed_starts"`

	FailedTests    []string  `json:"failed_tests"`
	StaticFindings *string   `json:"static_findings"`
	FlakyAccepted  []string  `json:"flaky_accepted"`
	RerunPassed    []string  `json:"rerun_passed"`
	RerunFailed    []string  `json:"rerun_failed"`
	FlakyExpired   []Expired `json:"flaky_expired"`
	CILogs         *string   `json:"ci_logs"`

	// The daemon's: the release a landing made (or why none), the head the owner approved, and the status a head's
	// test is about to get (set, the comment says "Tests passed" or "Not landed (...)").
	Release      *ReleaseEntry `json:"release"`
	ApprovedHead *string       `json:"approved_head"`
	TestStatus   string        `json:"test_status"`
}

// Cost is a dollar figure that remembers how the job wrote it: a whole number stays whole in the hidden marker, as
// Python's json.dumps wrote it.
type Cost struct {
	USD   float64
	whole bool
}

func (c *Cost) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &c.USD); err != nil {
		return err
	}
	c.whole = !strings.ContainsAny(string(data), ".eE")
	return nil
}

// PodReading is what the job read of its pod; a figure not recorded is nil.
type PodReading struct {
	Usable    *float64 `json:"usable"`
	CPUs      *float64 `json:"cpus"`
	Workers   *float64 `json:"workers"`
	LoadStart *float64 `json:"load_start"`
	LoadEnd   *float64 `json:"load_end"`
}

// Fitness is the reading taken of the host before the setup.
type Fitness struct {
	Free     *float64 `json:"free"`
	Slowdown *float64 `json:"slowdown"`
}

// Expired is a known-flaky entry that ran out: its test and its last day.
type Expired struct {
	Test    string `json:"test"`
	Expired string `json:"expired"`
}

// ReleaseEntry is what a landing's release did: its tag, or why none was made.
type ReleaseEntry struct {
	Tag   string `json:"tag"`
	Error string `json:"error"`
}

// ParseResult reads a result document.
func ParseResult(data []byte) (Result, error) {
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return Result{}, fmt.Errorf("the result is not usable: %w", err)
	}
	return r, nil
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// is says the text is there and equals want.
func is(p *string, want string) bool { return p != nil && *p == want }

// treeID is the tree commit id of a result, and false when the pod wrote anything but a full commit id.
func (r Result) treeID() bool {
	var tree string
	return json.Unmarshal(r.Tree, &tree) == nil && fullSHA.MatchString(tree)
}

// reason is why a result is not a success, in the job's words.
func (r Result) reason() string {
	switch {
	case r.Message != "":
		return r.Message
	case r.Outcome != "":
		return r.Outcome
	}
	return "Missing result"
}

// ResultStatus is the state and description a result gives the commit status of head, tested on base: only a result
// for this head and this base counts, and only one whose file was read and whose exit status says passed is a success.
func ResultStatus(r Result, head, base string) (state, description string) {
	_, failed := failures[r.Outcome]
	if !is(r.BranchHead, head) || !is(r.Base, base) {
		if r.Outcome == "tested" || failed {
			return "error", "No counted test result for this head and base"
		}
		return "error", r.reason()
	}
	if r.Outcome == "tested" {
		return testedStatus(r, base)
	}
	if failed && (r.Outcome == "merge_conflict" || (r.ResultRead != nil && *r.ResultRead)) {
		return "failure", failures[r.Outcome]
	}
	return "error", r.reason()
}

func testedStatus(r Result, base string) (string, string) {
	if r.ResultRead != nil && *r.ResultRead && r.ExitStatus != nil && *r.ExitStatus == 0 {
		if is(r.Scope, "none") {
			return "success", landing.NoChecksText(base)
		}
		if r.treeID() {
			return "success", landing.PassedText(base)
		}
	}
	return "error", "No counted test result"
}

// json is the figure as the hidden marker writes it: a whole number as written, any other as Python's repr.
func (c *Cost) json() string {
	if c.whole {
		return strconv.FormatFloat(c.USD, 'f', 0, 64)
	}
	return pyFloat(c.USD)
}
