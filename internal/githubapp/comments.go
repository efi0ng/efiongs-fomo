package githubapp

import (
	"context"
	"fmt"
	"time"
)

// Comment is one comment on a PR: its id, who wrote it, what it says, when it was posted (zero when GitHub gave no time) and
// its address.
type Comment struct {
	ID        int64
	Login     string
	Body      string
	CreatedAt time.Time
	URL       string
}

// ListComments is every comment on the PR, oldest first: it reads page after page until one is not full.
func (c *Client) ListComments(ctx context.Context, number int) ([]Comment, error) {
	got, err := getAll[struct {
		ID        int64     `json:"id"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
		HTMLURL   string    `json:"html_url"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
	}](ctx, c, fmt.Sprintf("/repos/%s/issues/%d/comments", c.Repo, number))
	if err != nil {
		return nil, err
	}
	all := make([]Comment, len(got))
	for i, g := range got {
		all[i] = Comment{ID: g.ID, Login: g.User.Login, Body: g.Body, CreatedAt: g.CreatedAt, URL: g.HTMLURL}
	}
	return all, nil
}

// PostComment adds a comment to the PR.
func (c *Client) PostComment(ctx context.Context, number int, body string) error {
	_, err := c.PostCommentAt(ctx, number, body)
	return err
}

// PostCommentAt adds a comment to the PR and gives its address.
func (c *Client) PostCommentAt(ctx context.Context, number int, body string) (string, error) {
	var made struct {
		HTMLURL string `json:"html_url"`
	}
	err := c.call(ctx, "POST", fmt.Sprintf("/repos/%s/issues/%d/comments", c.Repo, number), map[string]any{"body": body}, &made)
	return made.HTMLURL, err
}
