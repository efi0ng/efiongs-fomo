package githubapp

import (
	"context"
	"fmt"
	"strings"
)

// PR is the part of a pull request a submit reads.
type PR struct {
	Number    int            `json:"number"`
	NodeID    string         `json:"node_id"`
	HTMLURL   string         `json:"html_url"`
	Body      string         `json:"body"`
	Draft     bool           `json:"draft"`
	AutoMerge map[string]any `json:"auto_merge"`
}

// OpenPRFor is the open PR whose head is branch of this repository, or nil.
func (c *Client) OpenPRFor(ctx context.Context, branch string) (*PR, error) {
	owner := c.Repo[:strings.Index(c.Repo, "/")]
	var found []PR
	if err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/pulls?state=open&head=%s:%s", c.Repo, owner, branch), nil, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// OpenPR opens a PR from branch; a draft says so in the body of the request.
func (c *Client) OpenPR(ctx context.Context, branch, base, title, body string, draft bool) (*PR, error) {
	fields := map[string]any{"head": branch, "base": base, "title": title, "body": body}
	if draft {
		fields["draft"] = true
	}
	var pr PR
	if err := c.call(ctx, "POST", "/repos/"+c.Repo+"/pulls", fields, &pr); err != nil {
		return nil, err
	}
	return &pr, nil
}

// EditBody replaces the PR's description.
func (c *Client) EditBody(ctx context.Context, number int, body string) error {
	return c.call(ctx, "PATCH", fmt.Sprintf("/repos/%s/pulls/%d", c.Repo, number), map[string]any{"body": body}, nil)
}

// RequestReview asks login to review the PR.
func (c *Client) RequestReview(ctx context.Context, number int, login string) error {
	return c.call(ctx, "POST", fmt.Sprintf("/repos/%s/pulls/%d/requested_reviewers", c.Repo, number), map[string]any{"reviewers": []string{login}}, nil)
}

// ReviewAsked says whether login is already asked to review the PR. GitHub refuses to ask an App's request again for a
// code owner it asked itself when the PR left draft (422), and that refusal is no failure.
func (c *Client) ReviewAsked(ctx context.Context, number int, login string) bool {
	var pr struct {
		Requested []struct {
			Login string `json:"login"`
		} `json:"requested_reviewers"`
	}
	if err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/pulls/%d", c.Repo, number), nil, &pr); err != nil {
		return false
	}
	for _, r := range pr.Requested {
		if strings.EqualFold(r.Login, login) {
			return true
		}
	}
	return false
}

// MarkReady takes the PR with this GraphQL node id out of draft (REST cannot).
func (c *Client) MarkReady(ctx context.Context, nodeID string) error {
	return c.graphql(ctx, "mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { number } } }",
		nodeID, "the PR was not marked ready", nil)
}

// EnableAutoMerge turns on auto-merge by merge commit; a plan names the merge title "Land <plan>".
func (c *Client) EnableAutoMerge(ctx context.Context, nodeID, plan string) error {
	argument, headline, vars := "", "", map[string]any(nil)
	if plan != "" {
		argument, headline, vars = ", $title: String", ", commitHeadline: $title", map[string]any{"title": "Land " + plan}
	}
	return c.graphql(ctx, "mutation($id: ID!"+argument+") { enablePullRequestAutoMerge(input: {pullRequestId: $id, mergeMethod: MERGE"+headline+"}) { pullRequest { number } } }",
		nodeID, "auto-merge was not enabled", vars)
}

// AutoMergeRefusal turns on auto-merge unless it already is. A refusal is a note, not an error: the review the
// caller already asked for stays asked.
func (c *Client) AutoMergeRefusal(ctx context.Context, pr *PR, plan string) string {
	if pr.AutoMerge != nil {
		return ""
	}
	if err := c.EnableAutoMerge(ctx, pr.NodeID, plan); err != nil {
		reason := strings.TrimPrefix(strings.Join(strings.Fields(err.Error()), " "), "auto-merge was not enabled: ")
		return fmt.Sprintf("PR #%d: auto-merge was not enabled: %s", pr.Number, reason)
	}
	return ""
}

// SubmitInput is one plan's PR: the text is the caller's.
type SubmitInput struct {
	Plan        string // the plan slug: wip/<Plan> is the head, "Land <Plan>" the merge title
	Base        string
	Title, Body string
	Owner       string // the login asked to review
	Draft       bool   // a draft asks nothing; the next submit takes it out of draft
	DraftMarker string // in an open PR's old body, a failed edit keeps it: auto-merge then waits for a good submit
}

// SubmitResult is what a submit did. BodyErr is set when only the description edit failed: the PR is open and the
// review asked, so the caller reports it and exits 3 instead of stopping.
type SubmitResult struct {
	Message string
	BodyErr error
}

// Submit opens the plan's PR as the App, or rewrites the body of the one open (a push updated it), and asks the
// owner to review it. A failed body edit does not stop the rest.
func (c *Client) Submit(ctx context.Context, in SubmitInput) (SubmitResult, error) {
	branch := "wip/" + in.Plan
	existing, err := c.OpenPRFor(ctx, branch)
	if err != nil {
		return SubmitResult{}, err
	}
	pr := existing
	var bodyErr error
	if existing != nil {
		bodyErr = c.EditBody(ctx, existing.Number, in.Body)
	} else if pr, err = c.OpenPR(ctx, branch, in.Base, in.Title, in.Body, in.Draft); err != nil {
		return SubmitResult{}, err
	}
	keepsMarker := !in.Draft && bodyErr != nil && existing != nil && in.DraftMarker != "" && strings.Contains(existing.Body, in.DraftMarker)
	var message string
	if in.Draft {
		state := "a draft"
		if existing != nil && !existing.Draft {
			state = "open and not a draft (it was opened without --draft)"
		}
		message = fmt.Sprintf("PR #%d is %s for %s (%s); no review requested", pr.Number, state, branch, pr.HTMLURL)
	} else {
		if existing != nil && existing.Draft {
			if err := c.MarkReady(ctx, existing.NodeID); err != nil {
				return SubmitResult{}, err
			}
		}
		if err := c.RequestReview(ctx, pr.Number, in.Owner); err != nil && !c.ReviewAsked(ctx, pr.Number, in.Owner) {
			return SubmitResult{}, err
		}
		if existing != nil {
			message = fmt.Sprintf("PR #%d is open for %s and the push updated it: the owner must approve its new head commit (%s)", pr.Number, branch, pr.HTMLURL)
		} else {
			message = fmt.Sprintf("opened PR #%d for %s into %s (%s), review requested from %s", pr.Number, branch, in.Base, pr.HTMLURL, in.Owner)
		}
		if !keepsMarker {
			if note := c.AutoMergeRefusal(ctx, pr, in.Plan); note != "" {
				message += "\n" + note
			}
		}
	}
	if bodyErr != nil && keepsMarker {
		message += "\nThe old body keeps the draft marker, so the PR is held until the body is fixed or submit is run again."
	}
	return SubmitResult{Message: message, BodyErr: bodyErr}, nil
}
