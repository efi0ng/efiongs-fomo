package linear

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// Endpoint is Linear's GraphQL address; any other address gets the stand-in login only.
	Endpoint = "https://api.linear.app/graphql"
	// TokenEndpoint is where an app login's token is fetched.
	TokenEndpoint = "https://api.linear.app/oauth/token"
	// scope: every machine must ask for the same scopes, a different set replaces the app's tokens.
	scope = "read,write,app:assignable"
	// renewMargin is how long before expiry a cached token is no longer reused.
	renewMargin = time.Hour
)

// Login supplies the Authorization header. renew asks for a fresh one, after a 401.
type Login interface {
	Header(renew bool) (string, error)
	Renewable() bool
}

// PersonalKey is a personal API key, sent bare in the Authorization header.
type PersonalKey string

// Header returns the key.
func (k PersonalKey) Header(bool) (string, error) { return string(k), nil }

// Renewable is false: a key does not expire.
func (PersonalKey) Renewable() bool { return false }

// StandInLogin is the only login sent to an address other than Linear's.
const StandInLogin = PersonalKey("stand-in")

// AppLogin is an OAuth app's client_credentials token, sent as Bearer. It lasts 30 days and cannot be refreshed,
// so it is cached per client id outside any repository (the file the Python client shares) and fetched again
// near expiry or on a 401.
type AppLogin struct {
	clientID, secret string
	cacheFile        string
	tokenURL         string
	now              func() time.Time
	http             *http.Client
}

// NewAppLogin makes the login whose token is cached in cacheDir.
func NewAppLogin(clientID, secret, cacheDir string) *AppLogin {
	name := "linear-token-" + sanitise(clientID) + ".json"
	return &AppLogin{clientID: clientID, secret: secret, cacheFile: filepath.Join(cacheDir, name),
		tokenURL: TokenEndpoint, now: time.Now, http: &http.Client{Timeout: 30 * time.Second}}
}

// sanitise replaces every character outside A-Za-z0-9_- with "_", as the Python client names its file.
func sanitise(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r < 0x80 && (r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Renewable is true: a 401 is answered once with a fresh token.
func (*AppLogin) Renewable() bool { return true }

// Header returns "Bearer <token>": the cached token, else a fetched one; renew skips the cache.
func (a *AppLogin) Header(renew bool) (string, error) {
	if !renew {
		if token := a.cached(); token != "" {
			return "Bearer " + token, nil
		}
	}
	token, err := a.fetch()
	if err != nil {
		return "", err
	}
	return "Bearer " + token, nil
}

// cached is the stored token while it has more than an hour left, else "". expires_at is a float, as Python writes it.
func (a *AppLogin) cached() string {
	data, err := os.ReadFile(a.cacheFile)
	if err != nil {
		return ""
	}
	var c struct {
		AccessToken string  `json:"access_token"`
		ExpiresAt   float64 `json:"expires_at"`
	}
	if json.Unmarshal(data, &c) != nil || c.AccessToken == "" {
		return ""
	}
	if c.ExpiresAt-renewMargin.Seconds() > unixSeconds(a.now()) {
		return c.AccessToken
	}
	return ""
}

func unixSeconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func (a *AppLogin) fetch() (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {scope},
		"client_id": {a.clientID}, "client_secret": {a.secret}}
	reply, err := a.http.Post(a.tokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return "", unreachable(err)
	}
	defer reply.Body.Close()
	if reply.StatusCode >= 300 {
		return "", failf("Linear refused the app login (HTTP %d)", reply.StatusCode)
	}
	body, err := io.ReadAll(reply.Body)
	if err != nil {
		return "", unreachable(err)
	}
	var granted struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   any    `json:"expires_in"`
	}
	lifetime, ok := 0.0, false
	if json.Unmarshal(body, &granted) == nil && granted.AccessToken != "" {
		switch t := granted.ExpiresIn.(type) {
		case float64:
			lifetime, ok = t, true
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
			lifetime, ok = f, err == nil
		}
	}
	if !ok {
		return "", failf("Linear's token reply was not understood")
	}
	a.store(granted.AccessToken, unixSeconds(a.now())+lifetime)
	return granted.AccessToken, nil
}

// store writes the cache file atomically; a failure is silent, an uncached token still works.
func (a *AppLogin) store(token string, expiresAt float64) {
	data, err := json.Marshal(struct {
		AccessToken string  `json:"access_token"`
		ExpiresAt   float64 `json:"expires_at"`
	}{token, expiresAt})
	if err != nil || os.MkdirAll(filepath.Dir(a.cacheFile), 0o700) != nil {
		return
	}
	tmp := strings.TrimSuffix(a.cacheFile, ".json") + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	if os.Rename(tmp, a.cacheFile) != nil {
		os.Remove(tmp)
	}
}

// unreachable is the one line for a request that got no reply.
func unreachable(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return fmt.Errorf("cannot reach Linear: %v", err)
}
