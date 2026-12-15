// Package githubapp is the GitHub App's part of the plan tools: the App's token, a push as the App, git's credential
// helper answer and the pull request calls a submit makes. Settings are read by path at use; a token, a key or a
// key's contents never reach a message.
package githubapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// API is GitHub's REST root.
const API = "https://api.github.com"

// Client talks to GitHub as the App, for one repository ("owner/name") and one set of token permissions.
type Client struct {
	ClientID    string
	KeyFile     string
	Repo        string
	Permissions Permissions
	BaseURL     string       // API unless a test sets it
	HTTP        *http.Client // a 60 s timeout unless set
	Now         func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

// APIError is a reply GitHub gave (or failed to give); Status is 0 when there was no reply.
type APIError struct {
	Message string
	Status  int
}

func (e *APIError) Error() string { return e.Message }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) send(ctx context.Context, method, path, bearer string, body, out any) error {
	base := c.BaseURL
	if base == "" {
		base = API
	}
	httpc := c.HTTP
	if httpc == nil {
		httpc = &http.Client{Timeout: 60 * time.Second}
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "fomo-plan")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	label := method + " " + strings.SplitN(path, "?", 2)[0]
	resp, err := httpc.Do(req)
	if err != nil {
		// A transport error carries the url, never the headers; still drop the cause's text.
		return &APIError{Message: label + ": no reply from GitHub"}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return &APIError{Message: label + ": the reply could not be read"}
	}
	if resp.StatusCode >= 300 {
		text := string(data)
		if len(text) > 300 {
			text = text[:300]
		}
		return &APIError{Message: fmt.Sprintf("%s: %d %s", label, resp.StatusCode, c.redact(bearer, text)), Status: resp.StatusCode}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return &APIError{Message: label + ": the reply is not JSON"}
		}
	}
	return nil
}

func (c *Client) redact(secret, text string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "***")
}

func (c *Client) jwt() (string, error) { return AppJWT(c.ClientID, c.KeyFile, c.now()) }

// Token is an installation token for the repository only, with the client's permissions; it is minted again a
// minute before it expires.
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.expires.Add(-time.Minute).After(c.now()) {
		return c.token, nil
	}
	jwt, err := c.jwt()
	if err != nil {
		return "", err
	}
	var installation struct {
		ID int64 `json:"id"`
	}
	if err := c.send(ctx, "GET", "/repos/"+c.Repo+"/installation", jwt, nil, &installation); err != nil {
		return "", err
	}
	name := c.Repo[strings.LastIndex(c.Repo, "/")+1:]
	grant := map[string]any{"repositories": []string{name}, "permissions": c.Permissions}
	var made struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := c.send(ctx, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", installation.ID), jwt, grant, &made); err != nil {
		return "", err
	}
	c.token, c.expires = made.Token, made.ExpiresAt
	return c.token, nil
}

// call is one call with the installation token.
func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	token, err := c.Token(ctx)
	if err != nil {
		return err
	}
	return c.send(ctx, method, path, token, body, out)
}

// graphql runs a mutation on one node. GraphQL reports its errors in a 200 reply.
func (c *Client) graphql(ctx context.Context, query, nodeID, failure string, extra map[string]any) error {
	vars := map[string]any{"id": nodeID}
	for k, v := range extra {
		vars[k] = v
	}
	var reply struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.call(ctx, "POST", "/graphql", map[string]any{"query": query, "variables": vars}, &reply); err != nil {
		return err
	}
	if len(reply.Errors) > 0 {
		msgs := make([]string, len(reply.Errors))
		for i, e := range reply.Errors {
			msgs[i] = e.Message
		}
		return &APIError{Message: failure + ": " + strings.Join(msgs, "; ")}
	}
	return nil
}
