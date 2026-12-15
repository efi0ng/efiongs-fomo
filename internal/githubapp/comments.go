package githubapp

import (
	"context"
	"fmt"
	"time"
)

// Comment is one comment on a PR: who wrote it, what it says and when it was posted (zero when GitHub gave no time).
type Comment struct {
	Login     string
	Body      string
	CreatedAt time.Time
}

const commentsPerPage = 100

// ListComments is every comment on the PR, oldest first: it reads page after page until one is not full.
func (c *Client) ListComments(ctx context.Context, number int) ([]Comment, error) {
	var all []Comment
	for page := 1; ; page++ {
		var got []struct {
			Body      string    `json:"body"`
			CreatedAt time.Time `json:"created_at"`
			User      struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		path := fmt.Sprintf("/repos/%s/issues/%d/comments?per_page=%d&page=%d", c.Repo, number, commentsPerPage, page)
		if err := c.call(ctx, "GET", path, nil, &got); err != nil {
			return nil, err
		}
		for _, g := range got {
			all = append(all, Comment{Login: g.User.Login, Body: g.Body, CreatedAt: g.CreatedAt})
		}
		if len(got) < commentsPerPage {
			return all, nil
		}
	}
}

// PostComment adds a comment to the PR.
func (c *Client) PostComment(ctx context.Context, number int, body string) error {
	return c.call(ctx, "POST", fmt.Sprintf("/repos/%s/issues/%d/comments", c.Repo, number), map[string]any{"body": body}, nil)
}
