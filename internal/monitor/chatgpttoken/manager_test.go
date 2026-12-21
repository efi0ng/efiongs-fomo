package chatgpttoken

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Marker values: a test fails if one of these reaches a printed line or an error.
const (
	access0, refresh0 = "ACCESS-MARKER-0", "REFRESH-MARKER-0"
	access1, refresh1 = "ACCESS-MARKER-1", "REFRESH-MARKER-1"
)

// fakeAuth stands in for auth.openai.com: the token endpoint, the discovery document and the keys.
type fakeAuth struct {
	*httptest.Server
	key      *rsa.PrivateKey
	posts    atomic.Int32
	forms    []url.Values
	lock     sync.Mutex
	refuse   string        // an error code the token endpoint answers with
	hold     chan struct{} // when set, a token request waits until the test closes it
	idClaims map[string]any
}

func newFake(t *testing.T) *fakeAuth {
	t.Helper()
	fake := &fakeAuth{}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		n := fake.posts.Add(1)
		fake.lock.Lock()
		fake.forms = append(fake.forms, r.PostForm)
		fake.lock.Unlock()
		if fake.hold != nil {
			select {
			case <-fake.hold:
			case <-time.After(10 * time.Second): // a test that never releases fails on its own assertions, it does not hang
			}
		}
		if fake.refuse != "" {
			w.WriteHeader(http.StatusBadRequest)
			// The body echoes the token on purpose: nothing of it but the code may come out.
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": fake.refuse, "message": "bad " + r.PostForm.Get("refresh_token")}})
			return
		}
		answer := map[string]any{"access_token": fmt.Sprintf("ACCESS-MARKER-%d", n), "refresh_token": fmt.Sprintf("REFRESH-MARKER-%d", n), "token_type": "Bearer",
			"expires_in": 3600, "scope": "chatgpt.tokens.use.direct email offline_access openid profile resource.invoke"}
		if r.PostForm.Get("grant_type") == "authorization_code" {
			answer["id_token"] = fake.idToken()
		}
		_ = json.NewEncoder(w).Encode(answer)
	})
	mux.HandleFunc("/discovery", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"jwks_uri": fake.URL + "/jwks"})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		public := fake.key.PublicKey
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(public.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(public.E)).Bytes())}}})
	})
	fake.Server = httptest.NewServer(mux)
	t.Cleanup(fake.Close)
	return fake
}

func (f *fakeAuth) idToken() string {
	part := func(value any) string {
		raw, _ := json.Marshal(value)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	signed := part(map[string]string{"alg": "RS256", "kid": "k1"}) + "." + part(f.idClaims)
	digest := sha256.Sum256([]byte(signed))
	signature, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func manager(t *testing.T, fake *fakeAuth) *Manager {
	t.Helper()
	m := New(t.TempDir())
	m.Endpoints = Endpoints{Authorize: fake.URL + "/authorize", Token: fake.URL + "/token", Discovery: fake.URL + "/discovery"}
	return m
}

// signedIn stores a record whose access token has life left.
func signedIn(t *testing.T, m *Manager, life time.Duration) {
	t.Helper()
	now := m.Now()
	rec := &Record{ClientID: "oaiapp_testclient1234", HostID: "urn:uuid:x", Subject: "sub-1", AccessToken: access0, RefreshToken: refresh0,
		ExpiresAt: now.Add(life).Unix(), RefreshExpiresAt: now.Add(refreshLifetime).Unix()}
	if err := m.save(rec); err != nil {
		t.Fatal(err)
	}
}

func stored(t *testing.T, m *Manager) *Record {
	t.Helper()
	rec, err := m.Load()
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestAuthorizeURLAndPKCE(t *testing.T) {
	verifier, challenge := PKCE()
	digest := sha256.Sum256([]byte(verifier))
	if challenge != base64.RawURLEncoding.EncodeToString(digest[:]) || len(verifier) < 43 || strings.ContainsAny(challenge, "=+/") {
		t.Fatalf("challenge is not the unpadded base64url SHA-256 of a 43+ character verifier")
	}
	m := New(t.TempDir())
	parsed, _ := url.Parse(m.AuthorizeURL(nil, "urn:uuid:h", "http://127.0.0.1:1455/auth/callback", "st", "no", challenge))
	query := parsed.Query()
	want := map[string]string{"client_id": "dynamic_agent_client", "agent_name_hint": "efiongs-fomo monitor", "ext_agent_host_id": "urn:uuid:h",
		"response_type": "code", "redirect_uri": "http://127.0.0.1:1455/auth/callback", "resource": "https://api.openai.com/v1", "state": "st", "nonce": "no",
		"code_challenge_method": "S256", "code_challenge": challenge, "scope": "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"}
	if parsed.Scheme+"://"+parsed.Host+parsed.Path != "https://auth.openai.com/api/accounts/authorize" || len(query) != len(want) {
		t.Fatalf("address %s, %d parameters", parsed.Path, len(query))
	}
	for name, value := range want {
		if query.Get(name) != value {
			t.Errorf("%s = %q, want %q", name, query.Get(name), value)
		}
	}
	again := m.AuthorizeURL(&Record{ClientID: "oaiapp_1", Email: "a@example.com"}, "urn:uuid:h", "http://127.0.0.1:5/auth/callback", "st", "no", challenge)
	parsed, _ = url.Parse(again)
	if q := parsed.Query(); q.Get("client_id") != "oaiapp_1" || q.Has("agent_name_hint") || q.Get("login_hint") != "a@example.com" {
		t.Errorf("a returning sign-in reuses the issued client id and sends no agent name: %s", again)
	}
}

func TestLoginExchangesTheCodeAndStoresTheRegistration(t *testing.T) {
	fake := newFake(t)
	fake.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	m := manager(t, fake)
	browser := approvingBrowser(fake)
	if err := m.Login(LoginOptions{Open: browser, Port: -1, Wait: 20 * time.Second}); err != nil {
		t.Fatal(err)
	}
	form := fake.forms[0]
	for name, value := range map[string]string{"grant_type": "authorization_code", "client_id": "oaiapp_issued9876", "code": "the-code", "resource": resource} {
		if form.Get(name) != value {
			t.Errorf("exchange %s = %q, want %q", name, form.Get(name), value)
		}
	}
	if !strings.HasSuffix(form.Get("redirect_uri"), callbackPath) || len(form.Get("code_verifier")) < 43 || form.Has("client_secret") {
		t.Errorf("exchange sends the same redirect and the verifier, no secret: %v", form)
	}
	rec := stored(t, m)
	if rec.ClientID != "oaiapp_issued9876" || rec.AccessToken != access1 || rec.RefreshToken != refresh1 || rec.Subject != "sub-1" || !strings.HasPrefix(rec.HostID, "urn:uuid:") {
		t.Errorf("stored record is not the registration and its tokens")
	}
	if info, _ := os.Stat(m.path()); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("store file mode %v is not owner-only", info.Mode().Perm())
	}
	fake.idClaims["nonce"] = "another attempt's"
	if _, _, err := m.verifyIDToken(fake.idToken(), "oaiapp_issued9876", "this attempt's"); err == nil {
		t.Errorf("an id_token with another nonce was accepted")
	}
}

// approvingBrowser stands in for the owner's browser: it follows the sign-in to the loopback callback with a code and the issued client id.
func approvingBrowser(fake *fakeAuth) func(string) error {
	return func(address string) error {
		query := must(url.Parse(address)).Query()
		fake.idClaims = map[string]any{"iss": issuer, "aud": "oaiapp_issued9876", "sub": "sub-1", "email": "owner@example.com", "nonce": query.Get("nonce"),
			"exp": time.Now().Add(time.Hour).Unix()}
		back := query.Get("redirect_uri") + "?" + url.Values{"code": {"the-code"}, "state": {query.Get("state")}, "client_id": {"oaiapp_issued9876"}}.Encode()
		go func() {
			if response, err := http.Get(back); err == nil {
				response.Body.Close()
			}
		}()
		return nil
	}
}

// A damaged store is no reason to refuse a sign-in: the sign-in replaces it, and the same sign-in works on a missing one.
func TestASignInReplacesADamagedStore(t *testing.T) {
	fake := newFake(t)
	fake.key, _ = rsa.GenerateKey(rand.Reader, 2048)
	m := manager(t, fake)
	if err := os.WriteFile(m.path(), []byte(`{"refresh_token": "`+refresh0+`", broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Load(); !errors.Is(err, ErrDamaged) {
		t.Fatalf("a damaged file loaded as %v", err)
	}
	browser := approvingBrowser(fake)
	if err := m.Login(LoginOptions{Open: browser, Port: -1, Wait: 20 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if rec := stored(t, m); rec.AccessToken != access1 || rec.RefreshToken != refresh1 {
		t.Errorf("the damaged store was not replaced by the sign-in's tokens")
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func TestRefreshPersistsTheRotatedTokenBeforeReturning(t *testing.T) {
	fake := newFake(t)
	m := manager(t, fake)
	signedIn(t, m, 10*time.Minute)
	m.afterSave = func() { panic("the process dies after the exchange, before the caller has its answer") }
	func() {
		defer func() { _ = recover() }()
		_, _, _ = m.AccessToken(45 * time.Minute)
	}()
	if rec := stored(t, m); rec.RefreshToken != refresh1 || rec.AccessToken != access1 {
		t.Fatalf("the rotated refresh token was not on disk when the crash came")
	}
	_ = os.Remove(m.path() + ".lock") // a real crash leaves it; the next caller takes a stale one over after two minutes
	m.afterSave = nil
	token, expires, err := m.AccessToken(45 * time.Minute)
	if err != nil || token != access1 || fake.posts.Load() != 1 {
		t.Fatalf("after the crash the saved token is used with no second refresh: err %v, %d requests", err, fake.posts.Load())
	}
	if left := time.Until(expires); left < 59*time.Minute || left > 61*time.Minute {
		t.Errorf("expiry is %v away, want an hour", left)
	}
	form := fake.forms[0]
	if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != refresh0 || form.Get("client_id") != "oaiapp_testclient1234" ||
		form.Get("resource") != resource || form.Has("scope") {
		t.Errorf("refresh request is not the documented one: %v", form)
	}
}

func TestConcurrentCallersRefreshOnce(t *testing.T) {
	fake := newFake(t)
	fake.hold = make(chan struct{}) // the first refresh stays open until both callers are under way
	first, second := manager(t, fake), manager(t, fake)
	second.Dir = first.Dir // two managers on one store, as two processes are
	signedIn(t, first, time.Minute)
	var group sync.WaitGroup
	tokens := make([]string, 2)
	started := make(chan struct{}, 2)
	for i, m := range []*Manager{first, second} {
		group.Add(1)
		go func() {
			defer group.Done()
			started <- struct{}{}
			tokens[i], _, _ = m.AccessToken(45 * time.Minute)
		}()
	}
	<-started
	<-started
	close(fake.hold)
	group.Wait()
	if fake.posts.Load() != 1 || tokens[0] != access1 || tokens[1] != access1 {
		t.Fatalf("%d refreshes; both callers must get the one new token", fake.posts.Load())
	}
}

func TestRefreshedTokenShorterThanAskedIsAnErrorButStaysSaved(t *testing.T) {
	fake := newFake(t)
	m := manager(t, fake)
	signedIn(t, m, time.Minute)
	_, _, err := m.AccessToken(2 * time.Hour) // the fake's tokens last an hour
	if err == nil || !strings.Contains(err.Error(), "lasts ") || !strings.Contains(err.Error(), "2h0m0s") {
		t.Fatalf("error %v does not say what the new token lasts and what was asked", err)
	}
	if rec := stored(t, m); rec.RefreshToken != refresh1 {
		t.Fatalf("the rotated refresh token was lost: %q", rec.RefreshToken)
	}
}

func TestReusedRefreshTokenAsksForSignInAndLeavesTheFile(t *testing.T) {
	for _, code := range []string{"refresh_token_reused", "invalid_grant"} {
		fake := newFake(t)
		fake.refuse = code
		m := manager(t, fake)
		signedIn(t, m, time.Minute)
		before, _ := os.ReadFile(m.path())
		_, _, err := m.AccessToken(45 * time.Minute)
		var again *SignInAgainError
		if !errors.As(err, &again) || !strings.Contains(err.Error(), code) || strings.Contains(err.Error(), "vrl-token") {
			t.Fatalf("%s: error %v is not the sign-in-again one", code, err)
		}
		if strings.Contains(err.Error(), "MARKER") {
			t.Errorf("%s: the error holds a token", code)
		}
		if after, _ := os.ReadFile(m.path()); !bytes.Equal(before, after) {
			t.Errorf("%s: the store file changed", code)
		}
	}
}

func TestNoRefreshWhileEnoughLifeRemains(t *testing.T) {
	fake := newFake(t)
	m := manager(t, fake)
	signedIn(t, m, 50*time.Minute)
	token, _, err := m.AccessToken(45 * time.Minute)
	if err != nil || token != access0 || fake.posts.Load() != 0 {
		t.Fatalf("token with 50 minutes left was refreshed for a 45 minute ask: err %v, %d requests", err, fake.posts.Load())
	}
}

func TestNothingPrintedOrRaisedHoldsAToken(t *testing.T) {
	fake := newFake(t)
	m := manager(t, fake)
	signedIn(t, m, 30*time.Minute)
	var texts []string
	fake.refuse = "server_error" // not a sign-in-again code: a plain failure, the file kept
	_, _, err := m.AccessToken(45 * time.Minute)
	texts = append(texts, fmt.Sprint(err))
	fake.Close() // the endpoint gone: the transport's error
	_, _, err = m.AccessToken(45 * time.Minute)
	texts = append(texts, fmt.Sprint(err))
	_ = os.WriteFile(m.path(), []byte(`{"refresh_token": "`+refresh0+`", broken`), 0o600)
	_, err = m.Load()
	texts = append(texts, fmt.Sprint(err))
	for _, text := range texts {
		if text == "<nil>" || strings.Contains(text, "MARKER") || strings.Contains(text, "oaiapp_testclient") {
			t.Errorf("a token, the client id or no error in: %q", text)
		}
	}
}

// Claim: a renewal waits for the lock file another program holds, then reads what that program saved and renews nothing more.
func TestARenewalByAnotherProgramHoldingTheLockFileIsUsedNotRepeated(t *testing.T) {
	fake := newFake(t)
	m := manager(t, fake)
	signedIn(t, m, time.Minute)
	if err := os.WriteFile(m.path()+".lock", nil, 0o600); err != nil { // the other program's, made before this caller asks
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		token, _, _ := m.AccessToken(45 * time.Minute)
		got <- token
	}()
	time.Sleep(200 * time.Millisecond) // the caller is waiting on the lock, not renewing
	other := New(m.Dir)
	other.Now = m.Now
	rec := stored(t, m)
	rec.AccessToken, rec.RefreshToken, rec.ExpiresAt = access1, refresh1, m.Now().Add(time.Hour).Unix()
	if err := other.save(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(m.path() + ".lock"); err != nil {
		t.Fatal(err)
	}
	if token := <-got; token != access1 || fake.posts.Load() != 0 {
		t.Fatalf("token %q, %d renewals: the other program's saved token was not used as it was", token, fake.posts.Load())
	}
}
