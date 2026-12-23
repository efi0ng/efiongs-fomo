package mapcaretaker

import (
	"bytes"
	"encoding/json"
	"os"
)

// What a run of the submit ended as.
const (
	StatusPR      = "pr"      // committed, pushed, pull request opened
	StatusTrial   = "trial"   // committed locally; nothing pushed or opened
	StatusStopped = "stopped" // nothing committed: the pass left nothing finished, or the clone is not as it should be
	StatusFailed  = "failed"  // the run could not do its work, or committed and could not publish
)

// Why a run stopped or failed.
const (
	CauseGuard    = "guard"            // the pass changed what it may not
	CauseHead     = "head"             // the clone's head is not the audited one
	CauseNothing  = "nothing finished" // no card was reviewed in full and no list judged
	CauseChecks   = "checks"           // a project check fails even with nothing of the audit left
	CauseJudge    = "judge"            // the judge could not run (git, the word-limit command)
	CauseGit      = "git"              // the commit or the branch failed
	CauseIdentity = "identity"         // the App's commit identity could not be looked up
	CausePublish  = "publish"          // committed, but the push or the pull request failed
)

// LeftOut is something the audit did not use and why: the card's edit, its split, the invariant edit, or what a later
// pass changed.
type LeftOut struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// Sizes are the size of what a run changed.
type Sizes struct {
	LinesAdded          int `json:"lines_added"`
	LinesRemoved        int `json:"lines_removed"`
	InvariantsRemoved   int `json:"invariants_removed"`
	InvariantsRewritten int `json:"invariants_rewritten"`
	InvariantsStayed    int `json:"invariants_stayed"`
}

// Result is the file a run of `map-caretaker submit` writes. It is defined here once: the job that runs the audit, the
// schedule and the merge read this type.
type Result struct {
	Status string `json:"status"`
	// Cause and Reason say why a run stopped or failed.
	Cause  string `json:"cause,omitempty"`
	Reason string `json:"reason,omitempty"`
	Branch string `json:"branch,omitempty"`
	// PR and URL are the opened pull request; Head is the pushed commit (the local one, for a trial).
	PR   int    `json:"pr,omitempty"`
	URL  string `json:"url,omitempty"`
	Head string `json:"head,omitempty"`
	// Cards are the audited cards' paths. Reviewed holds those marked `Card-reviewed:`, Judged those marked
	// `Card-invariants-judged:`, Changed the files the commit changes, Dropped the cards whose edit was undone.
	Cards    []string  `json:"cards,omitempty"`
	Reviewed []string  `json:"reviewed,omitempty"`
	Judged   []string  `json:"judged,omitempty"`
	Changed  []string  `json:"changed,omitempty"`
	Dropped  []string  `json:"dropped,omitempty"`
	NewCards []string  `json:"new_cards,omitempty"`
	LeftOut  []LeftOut `json:"left_out,omitempty"`
	Counts   Sizes     `json:"counts"`
	// Model is the session's model. Harness and ModelUSD are the session's, which only the review run knows: the job
	// that reads this file fills them from the session's result.
	Model    string  `json:"model,omitempty"`
	Harness  string  `json:"harness,omitempty"`
	ModelUSD float64 `json:"model_usd,omitempty"`
}

// WriteResult writes the result to file.
func WriteResult(file string, r Result) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o644)
}

// ReadResult reads a result file; a file with a key the type lacks is refused.
func ReadResult(file string) (Result, error) {
	var r Result
	data, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return r, dec.Decode(&r)
}
