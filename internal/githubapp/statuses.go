package githubapp

import (
	"context"
	"fmt"
	"time"
)

// StatusRead is the token a status read needs: statuses and nothing that writes.
var StatusRead = Permissions{"statuses": "read", "metadata": "read"}

// Status is one commit status. Creator is the login that posted it: a status is only as trusted as its creator.
type Status struct {
	ID          int64     `json:"id"`
	State       string    `json:"state"`
	Context     string    `json:"context"`
	Description string    `json:"description"`
	TargetURL   string    `json:"target_url"`
	CreatedAt   time.Time `json:"created_at"`
	Creator     string    `json:"-"`
}

// Statuses is every status of the commit, newest first as GitHub lists them. It only reads.
func (c *Client) Statuses(ctx context.Context, sha string) ([]Status, error) {
	rows, err := getAll[struct {
		Status
		Creator struct {
			Login string `json:"login"`
		} `json:"creator"`
	}](ctx, c, fmt.Sprintf("/repos/%s/commits/%s/statuses", c.Repo, sha))
	if err != nil {
		return nil, err
	}
	all := make([]Status, len(rows))
	for i, row := range rows {
		all[i] = row.Status
		all[i].Creator = row.Creator.Login
	}
	return all, nil
}

// StatusDescriptionMax is the most characters GitHub keeps of a status description; PostStatus cuts at it.
const StatusDescriptionMax = 140

// PostStatus writes a commit status. The description is cut at StatusDescriptionMax characters; url, when not empty,
// is the status's target.
func (c *Client) PostStatus(ctx context.Context, sha, statusContext, state, description, url string) error {
	if r := []rune(description); len(r) > StatusDescriptionMax {
		description = string(r[:StatusDescriptionMax])
	}
	fields := map[string]any{"context": statusContext, "state": state, "description": description}
	if url != "" {
		fields["target_url"] = url
	}
	return c.call(ctx, "POST", fmt.Sprintf("/repos/%s/statuses/%s", c.Repo, sha), fields, nil)
}
