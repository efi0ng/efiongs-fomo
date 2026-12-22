// Package chatgpttoken is the ChatGPT login vault: one "Sign in with ChatGPT" registration of its own, kept in
// one owner-only file on the owner's machine, handing out one-hour access tokens. The refresh token never leaves the store file.
// Written from https://developers.openai.com/siwc/token-sharing-open-source (read 2026-12-07). No token value is ever put in an
// error or a printed line: errors name the field or OpenAI's error code.
package chatgpttoken

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

const (
	// AgentName is this utility's own name at registration (the docs: "your app's actual name, used consistently").
	AgentName          = "efiongs-fomo monitor"
	registrationClient = "dynamic_agent_client"
	resource           = "https://api.openai.com/v1"
	issuer             = "https://auth.openai.com"
	directScope        = "chatgpt.tokens.use.direct"
	scope              = "openid profile email offline_access resource.invoke " + directScope
	callbackPath       = "/auth/callback"
	refreshLifetime    = 30 * 24 * time.Hour // the token reference: a refresh token lives 30 days from the refresh that issued it
	storeFile          = "chatgpt.json"
)

// Endpoints are OpenAI's; a test points them at its own server.
type Endpoints struct{ Authorize, Token, Discovery string }

// OpenAI is the documented set. The revocation endpoint and the ID-token keys are read from the discovery document.
var OpenAI = Endpoints{
	Authorize: issuer + "/api/accounts/authorize",
	Token:     issuer + "/api/accounts/oauth/token",
	Discovery: issuer + "/.well-known/openid-configuration",
}

// Record is the whole store file: the registration and its current tokens.
type Record struct {
	ClientID          string          `json:"client_id"`
	HostID            string          `json:"ext_agent_host_id"`
	Subject           string          `json:"subject"`
	Email             string          `json:"email,omitempty"`
	AccessToken       string          `json:"access_token"`
	RefreshToken      string          `json:"refresh_token"`
	Scopes            []string        `json:"scopes"`
	ExpiresAt         int64           `json:"expires_at"`                    // Unix seconds
	RefreshExpiresAt  int64           `json:"refresh_expires_at"`            // Unix seconds
	EarliestRefreshAt json.RawMessage `json:"earliest_refresh_at,omitempty"` // kept as sent: the docs name the field and nothing more
	SavedAt           int64           `json:"saved_at"`
}

// Manager reads and renews the record in Dir.
type Manager struct {
	Dir       string
	Endpoints Endpoints
	HTTP      *http.Client
	Now       func() time.Time
	afterSave func() // tests: what runs between the rotated token reaching the disk and the caller getting its answer
}

// New is a manager on dir against OpenAI.
func New(dir string) *Manager {
	return &Manager{Dir: dir, Endpoints: OpenAI, HTTP: &http.Client{Timeout: 30 * time.Second}, Now: time.Now}
}

// ErrNotSignedIn is a missing store file.
var ErrNotSignedIn = errors.New("not signed in")

// ErrDamaged is a store file that is not the JSON this package writes; the next sign-in replaces it.
var ErrDamaged = errors.New("the ChatGPT login file is damaged")

// SignInAgainError is a refresh token OpenAI will not take any more; the store file is left as it is, for the next login to
// reuse its registration.
type SignInAgainError struct{ Code string }

func (e *SignInAgainError) Error() string {
	return fmt.Sprintf("OpenAI refused the refresh token (%s)", e.Code)
}

func (m *Manager) path() string { return filepath.Join(m.Dir, storeFile) }

// Load reads the record; ErrNotSignedIn when there is none.
func (m *Manager) Load() (*Record, error) {
	data, err := os.ReadFile(m.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotSignedIn
	}
	if err != nil {
		return nil, fmt.Errorf("token store not readable: %w", err)
	}
	var rec Record
	if json.Unmarshal(data, &rec) != nil { // the decoder's own message can quote the file
		return nil, ErrDamaged
	}
	return &rec, nil
}

// save replaces the file atomically with internal/privatefile: owner-only on every system (mode 0600 and a 0700 folder on Mac and Linux,
// an access list of the user alone on Windows), written before any content.
func (m *Manager) save(rec *Record) error {
	data, err := json.MarshalIndent(rec, "", " ")
	if err != nil {
		return errors.New("token record could not be encoded")
	}
	return privatefile.Write(m.path(), data)
}

func (m *Manager) life(rec *Record) time.Duration {
	return time.Unix(rec.ExpiresAt, 0).Sub(m.Now())
}

// Peek is the stored access token and its expiry. It has no way to reach the network.
func (m *Manager) Peek() (string, time.Time, error) {
	rec, err := m.Load()
	if err != nil {
		return "", time.Time{}, err
	}
	if rec.AccessToken == "" {
		return "", time.Time{}, ErrNotSignedIn
	}
	return rec.AccessToken, time.Unix(rec.ExpiresAt, 0), nil
}

var processLock sync.Mutex

// AccessToken returns an access token with at least minLife left, refreshing first when it has less. One refresh at a time,
// across processes; the rotated refresh token is on disk before the new access token is returned.
func (m *Manager) AccessToken(minLife time.Duration) (string, time.Time, error) {
	rec, err := m.Load()
	if err != nil {
		return "", time.Time{}, err
	}
	if rec.AccessToken != "" && m.life(rec) >= minLife {
		return rec.AccessToken, time.Unix(rec.ExpiresAt, 0), nil
	}
	processLock.Lock()
	defer processLock.Unlock()
	unlock, err := lockFile(m.path() + ".lock")
	if err != nil {
		return "", time.Time{}, err
	}
	defer unlock()
	if rec, err = m.Load(); err != nil { // another caller may have refreshed while this one waited
		return "", time.Time{}, err
	}
	if rec.AccessToken != "" && m.life(rec) >= minLife {
		return rec.AccessToken, time.Unix(rec.ExpiresAt, 0), nil
	}
	if rec.ClientID == "" || rec.RefreshToken == "" {
		return "", time.Time{}, &SignInAgainError{Code: "no refresh_token stored"}
	}
	// "omit scope to retain the grant" (Refreshing tokens).
	answer, err := m.token(url.Values{"grant_type": {"refresh_token"}, "client_id": {rec.ClientID}, "refresh_token": {rec.RefreshToken}, "resource": {resource}}, true)
	if err != nil {
		return "", time.Time{}, err
	}
	answer.into(rec, m.Now())
	if err := m.save(rec); err != nil {
		return "", time.Time{}, fmt.Errorf("the refreshed tokens could not be saved: %w", err)
	}
	if m.afterSave != nil {
		m.afterSave()
	}
	if life := m.life(rec); life < minLife { // the rotated tokens stay saved: the old refresh token is spent
		return "", time.Time{}, fmt.Errorf("the refreshed access token lasts %s, less than the %s asked for", life.Round(time.Second), minLife)
	}
	return rec.AccessToken, time.Unix(rec.ExpiresAt, 0), nil
}

type tokenAnswer struct {
	AccessToken       string          `json:"access_token"`
	RefreshToken      string          `json:"refresh_token"`
	IDToken           string          `json:"id_token"`
	ExpiresIn         float64         `json:"expires_in"`
	Scope             string          `json:"scope"`
	EarliestRefreshAt json.RawMessage `json:"earliest_refresh_at"`
}

func (a *tokenAnswer) into(rec *Record, now time.Time) {
	rec.AccessToken, rec.RefreshToken = a.AccessToken, a.RefreshToken
	rec.ExpiresAt = now.Add(time.Duration(a.ExpiresIn) * time.Second).Unix()
	rec.RefreshExpiresAt = now.Add(refreshLifetime).Unix()
	rec.EarliestRefreshAt = a.EarliestRefreshAt
	rec.SavedAt = now.Unix()
	if a.Scope != "" {
		rec.Scopes = strings.Fields(a.Scope)
	}
}

// The docs' "Unusable refresh token" codes (Refresh errors).
var unusable = map[string]bool{"invalid_grant": true, "invalid_refresh_token": true, "token_expired": true, "refresh_token_expired": true,
	"refresh_token_invalidated": true, "refresh_token_reused": true}

var codeShape = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// errorCode reads OpenAI's machine code from an error body without ever returning anything else from it. The docs do not show
// the body, so the three usual shapes are read: {"error":"code"}, {"error":{"code":"code"}} and {"code":"code"}.
func errorCode(body []byte) string {
	var shape struct {
		Error json.RawMessage `json:"error"`
		Code  string          `json:"code"`
	}
	_ = json.Unmarshal(body, &shape)
	var nested struct {
		Code string `json:"code"`
	}
	var flat string
	_ = json.Unmarshal(shape.Error, &flat)
	_ = json.Unmarshal(shape.Error, &nested)
	for _, code := range []string{nested.Code, flat, shape.Code} {
		if codeShape.MatchString(code) {
			return code
		}
	}
	return "no error code"
}

// token posts one grant to the token endpoint and checks the answer has what the docs say it has.
func (m *Manager) token(form url.Values, refresh bool) (*tokenAnswer, error) {
	response, err := m.HTTP.PostForm(m.Endpoints.Token, form)
	if err != nil {
		return nil, errors.New("the token endpoint could not be reached: " + netReason(err))
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode != http.StatusOK {
		code := errorCode(body)
		if refresh && unusable[code] {
			return nil, &SignInAgainError{Code: code}
		}
		return nil, fmt.Errorf("the token endpoint answered HTTP %d (%s)", response.StatusCode, code)
	}
	var answer tokenAnswer
	if json.Unmarshal(body, &answer) != nil {
		return nil, errors.New("the token endpoint's answer is not the JSON the docs describe")
	}
	for field, value := range map[string]string{"access_token": answer.AccessToken, "refresh_token": answer.RefreshToken} {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("the token endpoint's answer has no %s", field)
		}
	}
	if answer.ExpiresIn <= 0 {
		return nil, errors.New("the token endpoint's answer has no expires_in")
	}
	return &answer, nil
}

// netReason is a transport error without its URL (a URL never holds a token here, but nothing of a request is echoed).
func netReason(err error) string {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err.Error()
	}
	return "network error"
}

// lockFile is the cross-process lock: a file made exclusively and removed after, the same on Windows, Mac and Linux (no flock
// or LockFileEx). One older than two minutes is a crashed holder's (a refresh is cut off at 30 s) and is taken over.
func lockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			file.Close()
			return func() { os.Remove(path) }, nil
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > 2*time.Minute {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("another refresh did not finish in 60 s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type discovery struct {
	JWKSURI string `json:"jwks_uri"`
}

func (m *Manager) getJSON(address string, into any) error {
	response, err := m.HTTP.Get(address)
	if err != nil {
		return errors.New(netReason(err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(into)
}
