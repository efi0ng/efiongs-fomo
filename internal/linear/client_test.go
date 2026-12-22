package linear

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

const okReply = `{"data":{"teams":{"nodes":[]}}}`

// The guard: a real key and a real app login are never read for, fetched for or sent to another address.
func TestStandInGuard(t *testing.T) {
	dir := isolate(t)
	// A malformed .env would fail any read of it: the stand-in login reads nothing.
	writeFile(t, filepath.Join(dir, ".env"), "not a pair\n")
	f := newFake(t, func(request) (int, string) { return 200, `{"data":{"viewer":{"id":"u1"}}}` })
	env := NewEnv([]string{"LINEAR_API_URL=" + f.URL, "LINEAR_API_KEY=real-key", "LINEAR_CLIENT_ID=id",
		"LINEAR_CLIENT_SECRET=real-secret"}, dir, dir)
	c, err := ClientFromEnv(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(viewerQuery, nil); err != nil {
		t.Fatal(err)
	}
	seen := f.requests()
	if len(seen) != 1 || seen[0].auth != "stand-in" || seen[0].path == "/oauth/token" {
		t.Errorf("requests %+v: want one, authorised as stand-in", seen)
	}
	// Even a client given a real login by hand sends the stand-in to another address.
	NewClient(f.URL, PersonalKey("real-key")).Query(viewerQuery, nil)
	if got := f.requests()[1].auth; got != "stand-in" {
		t.Errorf("sent %q", got)
	}
}

func cacheFor(env *Env, clientID string) string {
	return filepath.Join(env.CacheDir(), "linear-token-"+sanitise(clientID)+".json")
}

// The token file's own rules: reused with more than an hour left, fetched again within it, written with two fields.
func TestTokenCacheReusedUntilAnHourIsLeft(t *testing.T) {
	dir := isolate(t)
	env := NewEnv(nil, dir, dir)

	id := "my app/1"
	file := cacheFor(env, id)
	if !strings.HasSuffix(file, "linear-token-my_app_1.json") {
		t.Errorf("the file name is sanitised: %s", file)
	}
	os.MkdirAll(filepath.Dir(file), 0o755)
	f := newFake(t, func(r request) (int, string) { return 200, `{"access_token":"fresh","expires_in":2592000}` })
	login := NewAppLogin(id, "secret", env.CacheDir())
	login.tokenURL = f.URL + "/oauth/token"
	now := time.Unix(1_800_000_000, 0)
	login.now = func() time.Time { return now }

	// A token Python wrote (a float expires_at) with more than an hour left is used; nothing is fetched.
	writeFile(t, file, fmt.Sprintf(`{"access_token": "from-python", "expires_at": %d.25}`, now.Unix()+3601))
	if h, err := login.Header(false); err != nil || h != "Bearer from-python" || len(f.requests()) != 0 {
		t.Errorf("header %q, %v, %d fetches", h, err, len(f.requests()))
	}
	// Within the hour it is fetched again, with Python's scope, and written back with Python's fields.
	writeFile(t, file, fmt.Sprintf(`{"access_token": "old", "expires_at": %d.5}`, now.Unix()+3599))
	if h, _ := login.Header(false); h != "Bearer fresh" {
		t.Errorf("header %q", h)
	}
	form := f.requests()[0].form
	if form.Get("scope") != "read,write,app:assignable" || form.Get("grant_type") != "client_credentials" ||
		form.Get("client_id") != id || form.Get("client_secret") != "secret" {
		t.Errorf("token request %v", form)
	}
	var stored map[string]any
	data, _ := os.ReadFile(file)
	if err := json.Unmarshal(data, &stored); err != nil || stored["access_token"] != "fresh" ||
		stored["expires_at"] != float64(now.Unix())+2592000 || len(stored) != 2 {
		t.Errorf("cache file %s (%v)", data, err)
	}
	if _, err := os.Stat(strings.TrimSuffix(file, ".json") + ".tmp"); err == nil {
		t.Error("the temporary file was left behind")
	}
}

func TestTokenRenewedOnceOn401AndUnwritableCacheIsSilent(t *testing.T) {
	dir := isolate(t)
	blocked := writeFile(t, filepath.Join(dir, "not-a-folder"), "x") // the cache folder cannot be made here
	tokens := 0
	f := newFake(t, func(r request) (int, string) {
		switch {
		case r.path == "/oauth/token":
			tokens++
			return 200, fmt.Sprintf(`{"access_token":"t%d","expires_in":"3600"}`, tokens)
		case r.auth == "Bearer t1":
			return 401, `{}`
		}
		return 200, okReply
	})
	login := NewAppLogin("id", "secret", filepath.Join(blocked, "cache"))
	login.tokenURL = f.URL + "/oauth/token"
	if _, err := testClient(f, login).Query("query { x }", nil); err != nil {
		t.Fatal(err)
	}
	var auths []string
	for _, r := range f.requests() {
		auths = append(auths, r.path+" "+r.auth)
	}
	want := "/oauth/token  /graphql Bearer t1 /oauth/token  /graphql Bearer t2"
	if got := strings.Join(auths, " "); got != want {
		t.Errorf("requests %q, want %q", got, want)
	}

	// A second 401 is final: one renewal only.
	always := newFake(t, func(r request) (int, string) {
		if r.path == "/oauth/token" {
			return 200, `{"access_token":"t","expires_in":3600}`
		}
		return 401, `{}`
	})
	login = NewAppLogin("id", "secret", filepath.Join(dir, "cache"))
	login.tokenURL = always.URL + "/oauth/token"
	if _, err := testClient(always, login).Query("query { x }", nil); err == nil || err.Error() != "Linear API returned HTTP 401" {
		t.Errorf("error %v", err)
	}
	if n := len(always.requests()); n != 4 {
		t.Errorf("%d requests, want token, query, token, query", n)
	}
}

func TestErrorLines(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"graphql errors in a 400", 400, `{"errors":[{"message":"bad one"},{"message":"bad two"},{}]}`, "Linear error: bad one; bad two; ?"},
		{"graphql errors in a 200", 200, `{"errors":[{"message":"nope"}],"data":null}`, "Linear error: nope"},
		{"an HTTP error without them", 500, `oops`, "Linear API returned HTTP 500"},
		{"an empty errors list is no error", 502, `{"errors":[]}`, "Linear API returned HTTP 502"},
		{"a reply that is not JSON", 200, `<html>`, "Linear's reply was not understood"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			f := newFake(t, func(request) (int, string) { return c.status, c.body })
			_, err := testClient(f, PersonalKey("k")).Query("query { x }", nil)
			if err == nil || err.Error() != c.want {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
	f := newFake(t, func(request) (int, string) { return 200, okReply })
	url := f.URL
	f.Close()
	_, err := NewClient(url, StandInLogin).Query("query { x }", nil)
	if err == nil || !strings.HasPrefix(err.Error(), "cannot reach Linear: ") || strings.Contains(err.Error(), url) {
		t.Errorf("error %v", err)
	}
}

func TestTokenFolderIsTheFactorysStateUnlessTheOldOneIsAllThereIs(t *testing.T) {
	dir := isolate(t)
	env := NewEnv([]string{"XDG_CACHE_HOME=" + filepath.Join(dir, "xdg")}, dir, dir)
	state, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: env.Get, Home: func() (string, error) { return dir, nil }}.State("linear")
	if got := env.CacheDir(); got != state {
		t.Errorf("default %q, want %q", got, state)
	}
	old := env.oldCacheDir()
	os.MkdirAll(old, 0o700)
	if got := env.CacheDir(); got != old {
		t.Errorf("old folder present, new absent: %q, want %q", got, old)
	}
	os.MkdirAll(state, 0o700)
	if got := env.CacheDir(); got != state {
		t.Errorf("both present: %q, want %q", got, state)
	}
}
