// Package tsauth is the Tailscale control API's key calls with an OAuth client: the token, the one tag the client may
// give, and a single-use auth key for it. A pod joins the tailnet with one (cistore) and so does a box (ci-box).
package tsauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultBase is the control API's address.
const DefaultBase = "https://api.tailscale.com"

// API is the Tailscale control API with an OAuth client. The client's id and secret are read through Creds at each
// call. Errors never carry a response body or a value.
type API struct {
	Base  string
	Creds func() (id, secret string, err error)
	HTTP  *http.Client
}

// Token is the client's access token and the tags it may give a key (the reply's own words, split).
type Token struct {
	Access string
	Tags   []string
}

var tagSeparators = regexp.MustCompile(`[,\s]+`)

// Token asks for an access token.
func (t *API) Token(ctx context.Context) (Token, error) {
	id, secret, err := t.Creds()
	if err != nil {
		return Token{}, err
	}
	form := url.Values{"client_id": {id}, "client_secret": {secret}, "grant_type": {"client_credentials"}}
	var tok struct {
		AccessToken string `json:"access_token"`
		Tags        string `json:"tags"`
	}
	if err := t.post(ctx, t.base()+"/api/v2/oauth/token", "application/x-www-form-urlencoded", "", []byte(form.Encode()), &tok); err != nil {
		return Token{}, fmt.Errorf("tailscale token: %w", err)
	}
	out := Token{Access: tok.AccessToken}
	for _, tag := range tagSeparators.Split(tok.Tags, -1) {
		if tag != "" {
			out.Tags = append(out.Tags, tag)
		}
	}
	return out, nil
}

// OneTag is the only tag the client may give a key; any other count is refused.
func (k Token) OneTag() (string, error) {
	if len(k.Tags) != 1 {
		return "", fmt.Errorf("the Tailscale OAuth client should have exactly one tag, it has %d", len(k.Tags))
	}
	return k.Tags[0], nil
}

// NewKey makes one auth key: single-use (not reusable), ephemeral, pre-approved, tagged with tag, and expiring after life.
func (t *API) NewKey(ctx context.Context, tag, description string, life time.Duration) (string, error) {
	tok, err := t.Token(ctx)
	if err != nil {
		return "", err
	}
	return t.NewKeyWith(ctx, tok, tag, description, life)
}

// NewKeyWith is NewKey with a token already asked for.
func (t *API) NewKeyWith(ctx context.Context, tok Token, tag, description string, life time.Duration) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"description":   description,
		"expirySeconds": int64(life.Seconds()),
		"capabilities": map[string]any{"devices": map[string]any{"create": map[string]any{
			"reusable": false, "ephemeral": true, "preauthorized": true, "tags": []string{tag}}}},
	})
	var key struct {
		Key string `json:"key"`
	}
	if err := t.post(ctx, t.base()+"/api/v2/tailnet/-/keys", "application/json", tok.Access, body, &key); err != nil {
		return "", fmt.Errorf("tailscale key: %w", err)
	}
	if key.Key == "" {
		return "", errors.New("tailscale key: the reply has no key")
	}
	return key.Key, nil
}

func (t *API) base() string {
	if t.Base == "" {
		return DefaultBase
	}
	return strings.TrimRight(t.Base, "/")
}

func (t *API) post(ctx context.Context, target, contentType, bearer string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad address")
	}
	req.Header.Set("Content-Type", contentType)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return errors.New("no answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("refused (%d)", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return errors.New("unreadable reply")
	}
	return nil
}
