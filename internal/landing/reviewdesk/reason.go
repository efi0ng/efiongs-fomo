package reviewdesk

import "fmt"

// why is one of the fixed reasons a public "Review: not run" comment may give. The pull request may be public, so no
// other text goes into it: only a plan key (letters, digits and -), a repository the daemon's own file names, a short head
// GitHub gave, or one of the job service's fixed states is ever filled in. What the job service itself said goes to the
// daemon's log, never to a comment.
type why int

const (
	planNotSlug why = iota
	notBranch
	notInRepo
	moved
	alreadyStarted
	alreadyResult
	tooLate
	noRecord
	endedNoAnswer
	jobEnded
	notStarted
	updating
)

var texts = map[why]string{
	planNotSlug:    "the request's plan is not a plan slug",
	notBranch:      "the pull request's branch is not wip/%s",
	notInRepo:      "the pull request's branch is not in %s",
	moved:          "the branch has moved to %s",
	alreadyStarted: "this head's review was already started",
	alreadyResult:  "this head already has a review result",
	tooLate:        "not started within 30 minutes",
	noRecord:       "the job service has no record of the job",
	endedNoAnswer:  "the job ended without an answer",
	jobEnded:       "the job %s",
	notStarted:     "the job was not started",
	updating:       "the job was not started: the daemon was being updated",
}

// reason is why a request is answered "not run": public is what the comment says, log what only the daemon's log gets.
type reason struct{ public, log string }

func say(w why, args ...any) reason { return reason{public: fmt.Sprintf(texts[w], args...)} }

func (r reason) because(log string) reason {
	r.log = log
	return r
}

// states are the job service's own words for a job that did not end by itself: the only ones a comment may name.
var states = map[string]bool{"killed": true, "stopped": true, "unknown": true}

// ended is the reason for a job in a state that is not running or ended; the job's error text is the log's.
func ended(state, detail string) reason {
	if !states[state] {
		state = "unknown"
	}
	return say(jobEnded, state).because(detail)
}

// The public words of the two reasons the review job gives when a head's one run is already used.
var (
	ReasonStarted = texts[alreadyStarted]
	ReasonResult  = texts[alreadyResult]
)
