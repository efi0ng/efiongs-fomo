package githubapp

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"time"
)

// Pull is a pull request as the queue reads it: GitHub's own fields, and for an open one its Reviews and the issue's
// label and review-dismissal Events, which OpenPRs adds. Times are GitHub's, in UTC; a time GitHub left null is zero.
type Pull struct {
	Number         int       `json:"number"`
	NodeID         string    `json:"node_id"`
	State          string    `json:"state"`
	Draft          bool      `json:"draft"`
	Body           string    `json:"body"`
	HTMLURL        string    `json:"html_url"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	MergedAt       time.Time `json:"merged_at"`
	MergeCommitSHA string    `json:"merge_commit_sha"`
	// Mergeable is nil while GitHub has not worked it out.
	Mergeable *bool `json:"mergeable"`
	// AutoMerge is set when auto-merge is on.
	AutoMerge *struct{} `json:"auto_merge"`
	Base      struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"` // null when the fork is gone
	} `json:"head"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`

	Reviews []Review `json:"-"`
	Events  []Event  `json:"-"`
}

// Merged says GitHub merged the pull request.
func (p Pull) Merged() bool { return !p.MergedAt.IsZero() }

// AutoMergeOn says auto-merge is on.
func (p Pull) AutoMergeOn() bool { return p.AutoMerge != nil }

// HasLabel says the label is on the pull request now.
func (p Pull) HasLabel(name string) bool {
	for _, l := range p.Labels {
		if l.Name == name {
			return true
		}
	}
	return false
}

// Review is one review of a pull request.
type Review struct {
	ID          int64     `json:"id"`
	State       string    `json:"state"`
	CommitID    string    `json:"commit_id"`
	SubmittedAt time.Time `json:"submitted_at"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

// Event is one event of the pull request's issue: a label put on or taken off, or a review dismissed.
type Event struct {
	Event     string    `json:"event"`
	CreatedAt time.Time `json:"created_at"`
	Actor     struct {
		Login string `json:"login"`
	} `json:"actor"`
	Label struct {
		Name string `json:"name"`
	} `json:"label"`
	DismissedReview struct {
		ReviewID int64  `json:"review_id"`
		State    string `json:"state"`
	} `json:"dismissed_review"`
}

// OpenPulls is the open pull requests without their reviews and events: one conditional read for each page.
func (c *Client) OpenPulls(ctx context.Context) ([]Pull, error) {
	return getAll[Pull](ctx, c, "/repos/"+c.Repo+"/pulls?state=open")
}

// OpenPRs is the open pull requests with their reviews and the label and review-dismissal events of their issues.
func (c *Client) OpenPRs(ctx context.Context) ([]Pull, error) {
	prs, err := c.OpenPulls(ctx)
	if err != nil {
		return nil, err
	}
	for i := range prs {
		if prs[i].Reviews, err = getAll[Review](ctx, c, fmt.Sprintf("/repos/%s/pulls/%d/reviews", c.Repo, prs[i].Number)); err != nil {
			return nil, err
		}
		if prs[i].Events, err = c.PullEvents(ctx, prs[i].Number); err != nil {
			return nil, err
		}
	}
	return prs, nil
}

// PullEvents is the label and review-dismissal events of the pull request's issue.
func (c *Client) PullEvents(ctx context.Context, number int) ([]Event, error) {
	events, err := getAll[Event](ctx, c, fmt.Sprintf("/repos/%s/issues/%d/events", c.Repo, number))
	if err != nil {
		return nil, err
	}
	var kept []Event
	for _, e := range events {
		if e.Event == "labeled" || e.Event == "unlabeled" || e.Event == "review_dismissed" {
			kept = append(kept, e)
		}
	}
	return kept, nil
}

// Approve gives an approving review of the pull request's commit sha, with body as its text.
func (c *Client) Approve(ctx context.Context, number int, sha, body string) error {
	return c.call(ctx, "POST", fmt.Sprintf("/repos/%s/pulls/%d/reviews", c.Repo, number), map[string]any{"event": "APPROVE", "commit_id": sha, "body": body}, nil)
}

// Pull is one pull request, in any state.
func (c *Client) Pull(ctx context.Context, number int) (Pull, error) {
	var pr Pull
	err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/pulls/%d", c.Repo, number), nil, &pr)
	return pr, err
}

// PullReviews is the pull request's reviews as GitHub has them now.
func (c *Client) PullReviews(ctx context.Context, number int) ([]Review, error) {
	return getAll[Review](ctx, c, fmt.Sprintf("/repos/%s/pulls/%d/reviews", c.Repo, number))
}

// ClosePull closes the pull request with its branch left alone.
func (c *Client) ClosePull(ctx context.Context, number int) error {
	return c.call(ctx, "PATCH", fmt.Sprintf("/repos/%s/pulls/%d", c.Repo, number), map[string]string{"state": "closed"}, nil)
}

// Mergeable says whether GitHub can merge the pull request; nil when it has still not worked it out after tries looks,
// pause apart (it works it out on the first ask).
func (c *Client) Mergeable(ctx context.Context, number, tries int, pause func(time.Duration)) (*bool, error) {
	for attempt := 1; ; attempt++ {
		pr, err := c.Pull(ctx, number)
		if err != nil || pr.Mergeable != nil || attempt >= tries {
			return pr.Mergeable, err
		}
		pause(2 * time.Second)
	}
}

// recentMerges is how many merges RecentMerges gives.
const recentMerges = 30

// RecentMerges is the newest merges into target by merge time, not by the last comment or edit: closed pull requests
// come by their last update, so it reads pages until one is older than the oldest merge it keeps.
func (c *Client) RecentMerges(ctx context.Context, target string) ([]Pull, error) {
	query := url.Values{"state": {"closed"}, "base": {target}, "sort": {"updated"}, "direction": {"desc"}, "per_page": {fmt.Sprint(perPage)}}.Encode()
	var newest []Pull
	for page := 1; ; page++ {
		var batch []Pull
		if err := c.getCached(ctx, fmt.Sprintf("/repos/%s/pulls?%s&page=%d", c.Repo, query, page), &batch); err != nil {
			return nil, err
		}
		for _, pr := range batch {
			if pr.Merged() {
				newest = append(newest, pr)
			}
		}
		sort.SliceStable(newest, func(i, j int) bool { return newest[i].MergedAt.After(newest[j].MergedAt) })
		if len(newest) > recentMerges {
			newest = newest[:recentMerges]
		}
		if len(batch) < perPage || (len(newest) == recentMerges && batch[len(batch)-1].UpdatedAt.Before(newest[recentMerges-1].MergedAt)) {
			return newest, nil
		}
	}
}

// BranchSHA is the commit the branch is at on GitHub.
func (c *Client) BranchSHA(ctx context.Context, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err := c.call(ctx, "GET", fmt.Sprintf("/repos/%s/git/ref/heads/%s", c.Repo, branch), nil, &ref)
	return ref.Object.SHA, err
}

// Behind says the base has commits the head lacks.
func (c *Client) Behind(ctx context.Context, head, base string) (bool, error) {
	var compared struct {
		AheadBy int `json:"ahead_by"`
	}
	err := c.getCached(ctx, fmt.Sprintf("/repos/%s/compare/%s...%s?per_page=1", c.Repo, head, base), &compared)
	return compared.AheadBy > 0, err
}

// UpdateBranch merges the base into the pull request's branch, as long as it is still at sha. A refusal is an APIError
// whose Status tells a conflict (409, or 422 for a stale head) from the rest.
func (c *Client) UpdateBranch(ctx context.Context, number int, sha string) error {
	return c.call(ctx, "PUT", fmt.Sprintf("/repos/%s/pulls/%d/update-branch", c.Repo, number), map[string]any{"expected_head_sha": sha}, nil)
}

// ApprovalPreserved says GitHub still counts the pull request as approved (its review decision), as it does for an
// approval it kept across a push.
func (c *Client) ApprovalPreserved(ctx context.Context, nodeID string) (bool, error) {
	var data struct {
		Node struct {
			ReviewDecision string `json:"reviewDecision"`
		} `json:"node"`
	}
	err := c.graphqlData(ctx, "query($id: ID!) { node(id: $id) { ... on PullRequest { reviewDecision } } }", nodeID,
		"the PR's review decision could not be read", nil, &data)
	return data.Node.ReviewDecision == "APPROVED", err
}

// BotLogin is the login the App's comments and statuses carry.
func (c *Client) BotLogin(ctx context.Context) (string, error) {
	jwt, err := c.jwt()
	if err != nil {
		return "", err
	}
	var app struct {
		Slug string `json:"slug"`
	}
	if err := c.send(ctx, "GET", "/app", jwt, nil, &app); err != nil {
		return "", err
	}
	if app.Slug == "" {
		return "", &APIError{Message: "GET /app: the reply names no App", Malformed: true}
	}
	return app.Slug + "[bot]", nil
}

// CommitMessages are the full messages of the pull request's commits (those the base does not have).
func (c *Client) CommitMessages(ctx context.Context, number int) ([]string, error) {
	commits, err := getAll[struct {
		Commit struct {
			Message string `json:"message"`
		} `json:"commit"`
	}](ctx, c, fmt.Sprintf("/repos/%s/pulls/%d/commits", c.Repo, number))
	messages := make([]string, len(commits))
	for i, item := range commits {
		messages[i] = item.Commit.Message
	}
	return messages, err
}
