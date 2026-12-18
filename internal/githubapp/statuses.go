package githubapp

import (
	"context"
	"fmt"
)

// StatusRead is the token a status read needs: statuses and nothing that writes.
var StatusRead = Permissions{"statuses": "read", "metadata": "read"}

// Status is one commit status. Creator is the login that posted it: a status is only as trusted as its creator.
type Status struct {
	State       string `json:"state"`
	Context     string `json:"context"`
	Description string `json:"description"`
	TargetURL   string `json:"target_url"`
	Creator     string `json:"-"`
}

const statusesPerPage = 100

// Statuses is every status of the commit, newest first as GitHub lists them. It only reads.
func (c *Client) Statuses(ctx context.Context, sha string) ([]Status, error) {
	var all []Status
	for page := 1; ; page++ {
		var got []struct {
			Status
			Creator struct {
				Login string `json:"login"`
			} `json:"creator"`
		}
		path := fmt.Sprintf("/repos/%s/commits/%s/statuses?per_page=%d&page=%d", c.Repo, sha, statusesPerPage, page)
		if err := c.call(ctx, "GET", path, nil, &got); err != nil {
			return nil, err
		}
		for _, g := range got {
			s := g.Status
			s.Creator = g.Creator.Login
			all = append(all, s)
		}
		if len(got) < statusesPerPage {
			return all, nil
		}
	}
}
