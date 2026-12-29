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
	// Limit is the most one call may take (the 60 s of HTTP stays the outer bound); 0 is no limit of its own.
	Limit time.Duration

	mu      sync.Mutex
	token   string
	expires time.Time

	cacheMu sync.Mutex
	cache   map[string]cachedReply // path -> the ETag and body of its last 200 reply
}

// APIError is a reply GitHub gave (or failed to give); Status is 0 when there was no reply. Malformed is a reply that
// came but is not the JSON it should be: waiting does not change it.
type APIError struct {
	Message   string
	Status    int
	Malformed bool
}

func (e *APIError) Error() string { return e.Message }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// reply is one answer of GitHub: its status, its ETag header and the body.
type reply struct {
	status int
	etag   string
	data   []byte
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// request is one call to GitHub, with the headers every call carries.
func (c *Client) request(ctx context.Context, method, path, bearer string, body io.Reader) (*http.Request, error) {
	base := c.BaseURL
	if base == "" {
		base = API
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "fomo-plan")
	return req, nil
}

// exchange makes one call and gives GitHub's answer whatever its status; only a call that got no usable answer is an error.
// ifNoneMatch, when set, asks GitHub to answer 304 while the thing is unchanged.
func (c *Client) exchange(ctx context.Context, method, path, bearer, ifNoneMatch string, body any) (reply, error) {
	return c.exchangeBy(ctx, c.httpClient(), method, path, bearer, ifNoneMatch, body)
}

// exchangeBy is exchange through the HTTP client given.
func (c *Client) exchangeBy(ctx context.Context, client *http.Client, method, path, bearer, ifNoneMatch string, body any) (reply, error) {
	if c.Limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Limit)
		defer cancel()
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return reply{}, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := c.request(ctx, method, path, bearer, reader)
	if err != nil {
		return reply{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	label := method + " " + strings.SplitN(path, "?", 2)[0]
	resp, err := client.Do(req)
	if err != nil {
		// A transport error carries the url, never the headers; still drop the cause's text.
		return reply{}, &APIError{Message: label + ": no reply from GitHub"}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return reply{}, &APIError{Message: label + ": the reply could not be read"}
	}
	return reply{status: resp.StatusCode, etag: resp.Header.Get("ETag"), data: data}, nil
}

// failure is the error of a reply that is neither a success nor a 304.
func (c *Client) failure(method, path, bearer string, r reply) *APIError {
	text := string(r.data)
	if runes := []rune(text); len(runes) > 300 {
		text = string(runes[:300])
	}
	label := method + " " + strings.SplitN(path, "?", 2)[0]
	return &APIError{Message: fmt.Sprintf("%s: %d %s", label, r.status, c.redact(bearer, text)), Status: r.status}
}

func (c *Client) send(ctx context.Context, method, path, bearer string, body, out any) error {
	r, err := c.exchange(ctx, method, path, bearer, "", body)
	if err != nil {
		return err
	}
	return c.read(method, path, bearer, r, out)
}

// read is the outcome of a reply: its refusal, or its body read into out when given.
func (c *Client) read(method, path, bearer string, r reply, out any) error {
	if r.status >= 300 {
		return c.failure(method, path, bearer, r)
	}
	if out != nil && len(r.data) > 0 {
		if err := json.Unmarshal(r.data, out); err != nil {
			return &APIError{Message: method + " " + strings.SplitN(path, "?", 2)[0] + ": the reply is not JSON", Malformed: true}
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
	if err := c.installation(ctx, jwt, &installation); err != nil {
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
	if made.Token == "" {
		return "", &APIError{Message: "the reply to the token request for " + c.Repo + " holds no token", Malformed: true}
	}
	c.token, c.expires = made.Token, made.ExpiresAt
	return c.token, nil
}

// installation reads the App's installation on the repository. GitHub redirects a moved repository's old name, and the
// token is asked for by name, so a followed redirect could give one for another repository of that name under the new
// owner: the redirect is refused.
func (c *Client) installation(ctx context.Context, jwt string, out any) error {
	client := *c.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	path := "/repos/" + c.Repo + "/installation"
	r, err := c.exchangeBy(ctx, &client, "GET", path, jwt, "", nil)
	if err != nil {
		return err
	}
	if r.status >= 300 && r.status < 400 {
		return &APIError{Message: c.Repo + " has moved or been renamed: give its new name", Status: r.status}
	}
	return c.read("GET", path, jwt, r, out)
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
	return c.graphqlData(ctx, query, nodeID, failure, extra, nil)
}

// graphqlData is graphql for a query: the reply's data is read into out when given.
func (c *Client) graphqlData(ctx context.Context, query, nodeID, failure string, extra map[string]any, out any) error {
	vars := map[string]any{"id": nodeID}
	for k, v := range extra {
		vars[k] = v
	}
	var reply struct {
		Data   json.RawMessage `json:"data"`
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
	if out != nil && json.Unmarshal(reply.Data, out) != nil {
		return &APIError{Message: failure + ": the reply is not what was asked for"}
	}
	return nil
}
