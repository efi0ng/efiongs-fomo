package answer

import "fmt"

// The reasons a public "Review: not run" comment may give. The pull request may be public, so no other text goes into it:
// what a tool, GitHub, Linear or a command said goes to the job's log only, scrubbed. Only a plan key, a repository the
// daemon's file names, a short head, or one of the fixed template names and blanks below is ever filled in.
const (
	reasonSettings   = "the repository's review settings or templates cannot be read"
	reasonLinear     = "the plan's issue cannot be read from Linear"
	reasonSlug       = "the plan's slug does not name its issue"
	reasonRefused    = "the review was refused before a pod was leased"
	reasonNoResult   = "the review ended with no result"
	reasonNotPosted  = "the result could not be posted"
	reasonUnfinished = "an earlier review run for this head did not finish"
	reasonCheckout   = "the review could not be set up"

	reasonNoModelLogin = "the repository's review settings give no [model_login] subject"
)

const (
	reviewHeading = "## Review prompt template"
	triageHeading = "## Triage prompt template"
)

// blanks are the places of a prompt template the job fills, in one pass.
var blanks = []string{"<branch>", "<the plan's description>", "<each step's text and evidence plan>", "<the progress log's path>"}

func reasonTemplate(heading string) string {
	return fmt.Sprintf("the repository's template '%s' cannot be read", heading[len("## "):])
}

func reasonBlank(blank string) string {
	return fmt.Sprintf("the repository's review template lacks %s", blank)
}

// notRun is why a request is answered "not run": public is the comment's words, log what only the job's log gets.
type notRun struct{ public, log string }

func (n notRun) Error() string { return n.public }
