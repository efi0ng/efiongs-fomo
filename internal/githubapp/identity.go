package githubapp

import (
	"context"
	"fmt"
	"net/url"
)

// CommitIdentity is the name and noreply email GitHub shows as this App on a commit: the App's bot user and its numeric
// id. A lookup that fails is an error, never a fixed identity.
func (c *Client) CommitIdentity(ctx context.Context) (name, email string, err error) {
	login, err := c.BotLogin(ctx)
	if err != nil {
		return "", "", err
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := c.call(ctx, "GET", "/users/"+url.PathEscape(login), nil, &user); err != nil {
		return "", "", err
	}
	if user.ID == 0 {
		return "", "", &APIError{Message: "the App's bot user has no id", Malformed: true}
	}
	return login, fmt.Sprintf("%d+%s@users.noreply.github.com", user.ID, login), nil
}
