package audit

import (
	"context"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// AnswerName is the file in the audit's folder that says how its run went.
const AnswerName = "job.json"

// Answer is what the audit's job leaves in its folder: when it started, then the result the audit wrote, or why there
// is none. A refusal before any pod was leased (NoPod, Refused) cost nothing.
type Answer struct {
	Started string `json:"started"`
	Card    string `json:"card,omitempty"`
	// NoPod is the reason no pod was free; Refused is the reason the run was turned away before any lease (no login, a cap).
	NoPod   string `json:"no_pod,omitempty"`
	Refused string `json:"refused,omitempty"`
	// CostUSD is the pod's and the model's dollars together; nil when it is not known.
	CostUSD *float64 `json:"cost_usd"`
	// Cause says why the run ended with no result.
	Cause  string               `json:"cause,omitempty"`
	Result *mapcaretaker.Result `json:"result"`
}

// madeBy says whether the answer was written by the job and not left by an earlier run: it started after the service
// started the job.
func (a Answer) madeBy(started time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, a.Started)
	return err == nil && !started.IsZero() && !at.Before(started)
}

// Pull is an open pull request of the audit, as the task reads it.
type Pull struct {
	Number int
	Branch string
	Head   string
	// Mergeable is nil while GitHub has not worked it out.
	Mergeable *bool
	// ChangesRequested is true when the project's owner asked for changes: the pull request then waits for them.
	ChangesRequested bool
	// EverAsked is true when the owner asked for changes at any time: a close for the pull request's age is then held.
	EverAsked bool
	// Approved is true when the project's owner approved its head: such a pull request is the owner's to land or close.
	Approved bool
	// Opened is when the pull request was opened.
	Opened time.Time
}

// Forge is the project's repository as the task uses it. Each call is made under the daemon's 30-second limit.
type Forge interface {
	// Pulls are the open pull requests whose branch is an audit's.
	Pulls(ctx context.Context) ([]Pull, error)
	// Close posts the comment on the pull request, closes it and deletes its branch (at its head).
	Close(ctx context.Context, p Pull, comment string) error
}

// Cards chooses the card to audit.
type Cards interface {
	// Next is the first card of the audit order that is not in skip; found is false when none is left.
	Next(ctx context.Context, skip []string) (card string, found bool, err error)
}
