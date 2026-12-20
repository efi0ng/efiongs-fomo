package pmcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

// pullRequests is, for each product with a repository, its open pull requests.
func (c *checker) pullRequests(ctx context.Context) []Part {
	var products []Product
	for _, p := range c.readable() {
		if p.Repo != "" {
			products = append(products, p)
		}
	}
	parts := make([]Part, len(products))
	var wg sync.WaitGroup
	for i, p := range products {
		wg.Add(1)
		go func() {
			defer wg.Done()
			parts[i] = c.prList(ctx, p)
		}()
	}
	wg.Wait()
	return parts
}

type check struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`    // a check run
	Context    string `json:"context"` // a commit status
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
	StartedAt  string `json:"startedAt"`
}

type pullRequest struct {
	Number      int     `json:"number"`
	Title       string  `json:"title"`
	HeadRefName string  `json:"headRefName"`
	IsDraft     bool    `json:"isDraft"`
	Review      string  `json:"reviewDecision"`
	Mergeable   string  `json:"mergeable"`
	Checks      []check `json:"statusCheckRollup"`
}

func (c *checker) prList(ctx context.Context, p Product) Part {
	heading := "PRs " + p.Repo
	r := c.Run.Run(ctx, Call{Argv: []string{"gh", "pr", "list", "--state", "open", "--limit", "1000", "--repo", p.Repo, "--json",
		"number,title,headRefName,isDraft,reviewDecision,mergeable,statusCheckRollup"}, Dir: p.Dir, Timeout: ghLimit})
	if why := r.reason("gh pr list"); why != "" {
		return fail(heading, why)
	}
	var prs []pullRequest
	if err := json.Unmarshal([]byte(r.Stdout), &prs); err != nil {
		return fail(heading, "gh pr list: the list is not JSON")
	}
	part := Part{Heading: heading}
	for _, pr := range prs {
		part.Lines = append(part.Lines, pr.line())
	}
	return part
}

func (pr pullRequest) line() string {
	words := []string{fmt.Sprintf("#%d %s (%s)", pr.Number, pr.Title, pr.HeadRefName), testsWord(pr.Checks)}
	switch pr.Review {
	case "APPROVED":
		words = append(words, "approved")
	case "CHANGES_REQUESTED":
		words = append(words, "changes requested")
	case "REVIEW_REQUIRED":
		words = append(words, "needs approval")
	}
	switch pr.Mergeable {
	case "CONFLICTING":
		words = append(words, "conflicts")
	case "UNKNOWN":
		words = append(words, "conflicts unknown")
	}
	if pr.IsDraft {
		words = append(words, "draft")
	}
	return strings.Join(words, " ")
}

// name is what a check is called: its own name, or a commit status's context.
func (k check) name() string {
	if k.Name != "" {
		return k.Name
	}
	return k.Context
}

// isStatus is a commit status; a check run is the other kind.
func (k check) isStatus() bool { return k.Typename == "StatusContext" || k.State != "" }

// key tells entries apart: runs of one check run name are one check, and a commit status is its own entry even when a
// check run has the same name.
func (k check) key() string {
	if k.isStatus() {
		return "status:" + k.name()
	}
	return "run:" + k.name()
}

// when is the time the check began, which orders several runs of one check; the timestamps sort as text. A run that
// has not started has no time (GitHub gives "" or the year 1) and is the newest there is.
func (k check) when() string {
	if k.StartedAt == "" || strings.HasPrefix(k.StartedAt, "0001") {
		return "9999"
	}
	return k.StartedAt
}

type outcome int

const (
	passed outcome = iota
	running
	failedCheck
)

// outcome reads both kinds of entry GitHub gives: a check run (status, conclusion) and a commit status (state).
func (k check) outcome() outcome {
	if k.isStatus() {
		switch strings.ToUpper(k.State) {
		case "SUCCESS":
			return passed
		case "PENDING", "EXPECTED":
			return running
		}
		return failedCheck
	}
	if !strings.EqualFold(k.Status, "COMPLETED") {
		return running
	}
	switch strings.ToUpper(k.Conclusion) {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return passed
	}
	return failedCheck
}

// testsWord is what the head's checks say: failed (with their names) while others still run, else running, else
// passed, else none. Of several runs of one check only the newest counts, as in `gh pr checks`; a later entry wins a tie.
func testsWord(checks []check) string {
	newest := map[string]check{}
	var order []string
	for _, k := range checks {
		key := k.key()
		prev, ok := newest[key]
		if !ok {
			order = append(order, key)
		}
		if !ok || k.when() >= prev.when() {
			newest[key] = k
		}
	}
	var failedNames []string
	anyRunning := false
	for _, key := range order {
		switch newest[key].outcome() {
		case failedCheck:
			failedNames = append(failedNames, newest[key].name())
		case running:
			anyRunning = true
		}
	}
	switch {
	case len(failedNames) > 0:
		return "tests failed: " + strings.Join(failedNames, ", ")
	case anyRunning:
		return "tests running"
	case len(order) == 0:
		return "no tests"
	}
	return "tests passed"
}
