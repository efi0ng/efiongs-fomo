// Package linear is a client for Linear's GraphQL API: the login, the transport and the commands' queries.
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client sends GraphQL queries with one login.
type Client struct {
	endpoint string
	login    Login
	http     *http.Client
	ctx      context.Context // nil: no deadline but the HTTP client's own
}

// NewClient sends to endpoint with login. Any address but Linear's gets the made-up stand-in login, so no real key
// or token is read or fetched for it, or sent to it.
func NewClient(endpoint string, login Login) *Client {
	if endpoint != Endpoint {
		login = StandInLogin
	}
	return &Client{endpoint: endpoint, login: login, http: &http.Client{Timeout: 30 * time.Second}}
}

// ClientFromEnv is the client for the login in env; LINEAR_API_URL (environment only) points it at a stand-in API,
// for which no login is read.
func ClientFromEnv(env *Env) (*Client, error) {
	endpoint := env.Get("LINEAR_API_URL")
	if endpoint == "" {
		endpoint = Endpoint
	}
	if endpoint != Endpoint {
		return NewClient(endpoint, StandInLogin), nil
	}
	login, err := env.FindLogin()
	if err != nil {
		return nil, err
	}
	return NewClient(Endpoint, login), nil
}

// WithContext is the client whose requests end with ctx: a request not yet sent is never sent, one in flight is
// cancelled. The receiver is unchanged.
func (c *Client) WithContext(ctx context.Context) *Client {
	copied := *c
	copied.ctx = ctx
	return &copied
}

func (c *Client) post(payload []byte, header string) (*http.Response, error) {
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", header)
	req.Header.Set("Content-Type", "application/json")
	return c.http.Do(req)
}

// send returns Linear's reply: an HTTP error whose body holds GraphQL errors counts as a reply. A 401 with a
// renewable login is retried once with a fresh token.
func (c *Client) send(payload []byte) (*Object, error) {
	for renew := false; ; renew = true {
		header, err := c.login.Header(renew)
		if err != nil {
			return nil, err
		}
		reply, err := c.post(payload, header)
		if err != nil {
			return nil, unreachable(err)
		}
		body, err := io.ReadAll(reply.Body)
		reply.Body.Close()
		if err != nil {
			return nil, unreachable(err)
		}
		if reply.StatusCode == http.StatusUnauthorized && c.login.Renewable() && !renew {
			continue
		}
		decoded, derr := Decode(bytes.NewReader(body))
		obj, _ := decoded.(*Object)
		if reply.StatusCode >= 300 {
			if derr == nil && truthy(obj.Get("errors")) {
				return obj, nil
			}
			return nil, failf("Linear API returned HTTP %d", reply.StatusCode)
		}
		if derr != nil || obj == nil {
			return nil, failf("Linear's reply was not understood")
		}
		return obj, nil
	}
}

// Query runs one GraphQL query and returns its data object.
func (c *Client) Query(text string, variables map[string]any) (*Object, error) {
	if variables == nil {
		variables = map[string]any{}
	}
	payload, err := json.Marshal(map[string]any{"query": text, "variables": variables})
	if err != nil {
		return nil, err
	}
	reply, err := c.send(payload)
	if err != nil {
		return nil, err
	}
	if errs := reply.Get("errors"); truthy(errs) {
		var messages []string
		list, _ := errs.([]any)
		for _, e := range list {
			message := "?"
			if m, ok := asObject(e).Get("message").(string); ok {
				message = m
			}
			messages = append(messages, message)
		}
		return nil, failf("Linear error: %s", strings.Join(messages, "; "))
	}
	data := asObject(reply.Get("data"))
	if data == nil {
		return nil, failf("Linear's reply had no data")
	}
	return data, nil
}
