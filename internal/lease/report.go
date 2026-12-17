package lease

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// How a run ended.
const (
	EndDone    = "done"    // COMMAND ran to its end (its exit status is CommandExit)
	EndCap     = "cap"     // the spend cap ended the pod while COMMAND ran
	EndStopped = "stopped" // the lease command was interrupted, or the lease could not be kept
	EndError   = "error"   // the lease command itself failed (the pool, the key or a file), not COMMAND
	EndNoPod   = "no pod"  // no fit pod was had: the pool refused, renting ran out, or too many starts failed
)

// The exit status of the lease command for each ending. A failed COMMAND under "done" is ExitCommandFailed; its own
// status is in the report.
const (
	ExitDone          = 0
	ExitCommandFailed = 1
	ExitCap           = 3
	ExitStopped       = 4
	ExitNoPod         = 5
	ExitLeaseFailed   = 6 // the lease command itself failed: the pool, the key, the progress file or the report
)

// PodReport is one pod the run held: why it ended and what it cost, in dollars.
type PodReport struct {
	Name         string  `json:"name"`
	Provider     string  `json:"provider"`
	Card         string  `json:"card,omitempty"`
	PricePerHour float64 `json:"price_per_hour"`
	Ended        string  `json:"ended"` // done, cap, stopped, unfit, late, lease lost
	CostUSD      float64 `json:"cost_usd"`
	CostKnown    bool    `json:"cost_known"` // false: the pool's figure was not had and CostUSD is the pod's time at its price
	ReleaseError string  `json:"release_error,omitempty"`
}

// FailedStart is a start that gave no pod to run on: a pod dropped as unfit or late, or a rental the pool gave up.
type FailedStart struct {
	Provider string `json:"provider,omitempty"`
	Why      string `json:"why"`
}

// Report is what the run tells the project. It never holds a lease id.
type Report struct {
	End          string        `json:"end"`
	Reason       string        `json:"reason,omitempty"` // why there was no pod, or the lease was lost
	CommandExit  *int          `json:"command_exit,omitempty"`
	Pods         []PodReport   `json:"pods"`
	FailedStarts []FailedStart `json:"failed_starts"`
	TotalUSD     float64       `json:"total_usd"`
}

// ExitCode is the lease command's exit status for the report.
func (r Report) ExitCode() int {
	switch r.End {
	case EndDone:
		if r.CommandExit != nil && *r.CommandExit != 0 {
			return ExitCommandFailed
		}
		return ExitDone
	case EndCap:
		return ExitCap
	case EndStopped:
		return ExitStopped
	case EndError:
		return ExitLeaseFailed
	}
	return ExitNoPod
}

// Write puts the report in a file, replacing it whole.
func (r Report) Write(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
