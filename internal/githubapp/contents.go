package githubapp

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
)

// DefaultBranchFile is the text of the file at path on the repository's default branch: its contents as GitHub keeps
// them, never a pull request's head. A daemon reads a repository's own settings this way.
func (c *Client) DefaultBranchFile(ctx context.Context, path string) (string, error) {
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.call(ctx, "GET", "/repos/"+c.Repo, nil, &repo); err != nil {
		return "", err
	}
	var found struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	target := fmt.Sprintf("/repos/%s/contents/%s?ref=%s", c.Repo, escapePath(path), url.QueryEscape(repo.DefaultBranch))
	if err := c.call(ctx, "GET", target, nil, &found); err != nil {
		return "", err
	}
	if found.Type != "file" || found.Encoding != "base64" {
		return "", &APIError{Message: fmt.Sprintf("%s on %s's default branch is not a file GitHub gave in full", path, c.Repo)}
	}
	text, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\n", "", "\r", "").Replace(found.Content))
	if err != nil {
		return "", &APIError{Message: fmt.Sprintf("%s on %s's default branch is not readable text", path, c.Repo), Malformed: true}
	}
	return string(text), nil
}

// escapePath escapes each segment of a repository path and keeps the slashes.
func escapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
