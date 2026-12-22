package logins

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/chatgpttoken"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
)

// Made-up tokens: a test fails when one of them reaches a log line, a failure's words or a reading.
const (
	chatgptAccess  = "MADE-UP-ACCESS-TOKEN"
	chatgptRefresh = "MADE-UP-REFRESH-TOKEN"
	oldClaude      = "sk-ant-oat01-OLD-made-up-token-0000000000000000000000000000"
	newClaude      = "sk-ant-oat01-NEW-made-up-token-1111111111111111111111111111"
)

var at = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

// service is a Service on a new folder, its clock fixed at `at`, with a stand-in for OpenAI's token endpoint that answers with status
// and body and counts the requests, and a Claude runner that gives what the test sets.
func service(t *testing.T, status int, body string) (*Service, *atomic.Int32, *[]string) {
	t.Helper()
	requests := &atomic.Int32{}
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(openai.Close)
	var logged []string
	var mu sync.Mutex
	s := New(t.TempDir(), func(line string) { mu.Lock(); logged = append(logged, line); mu.Unlock() })
	s.Now = func() time.Time { return at }
	s.ChatGPT.Now = s.Now
	s.ChatGPT.Endpoints = chatgpttoken.Endpoints{Token: openai.URL + "/token"}
	s.Open = func(string) error { return errors.New("the test opens no browser") }
	return s, requests, &logged
}

// storeChatGPT writes the stored login: an access token with life left, a refresh token that ends in refreshDays.
func storeChatGPT(t *testing.T, s *Service, life time.Duration, refreshDays float64) {
	t.Helper()
	rec := chatgpttoken.Record{ClientID: "client-1", Subject: "sub-1", AccessToken: chatgptAccess, RefreshToken: chatgptRefresh,
		ExpiresAt: at.Add(life).Unix(), RefreshExpiresAt: at.Add(time.Duration(refreshDays * 24 * float64(time.Hour))).Unix(), SavedAt: at.Unix()}
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(s.Dir, "chatgpt.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func storeClaude(t *testing.T, s *Service, token string) {
	t.Helper()
	if err := s.saveClaude(token); err != nil {
		t.Fatal(err)
	}
}

func claudeOn(t *testing.T, s *Service) string {
	t.Helper()
	rec, _, _ := s.loadClaude()
	return rec.Token
}

// A refusal that needs a sign-in prompts and is asked once, however often the monitor looks; any other failure is asked again, and a
// failure that goes on is logged once. A sign-in that does not finish leaves the refusal where it is.
func TestARefusedRenewalPromptsAndIsNotRetriedButAnyOtherFailureIs(t *testing.T) {
	refused, askedRefused, _ := service(t, 400, `{"error":"invalid_grant","error_description":"`+chatgptRefresh+`"}`)
	storeChatGPT(t, refused, 5*time.Minute, 20)
	for range 3 {
		refused.Renew()
	}
	if got := askedRefused.Load(); got != 1 {
		t.Errorf("a refused login was asked for %d times, want once", got)
	}
	if state := refused.Readings()[0]; !state.Refused || !state.SignedIn {
		t.Errorf("a refusal reads as %+v", state)
	}
	refused.signInChatGPTAndWait(t)
	if state := refused.Readings()[0]; !state.Refused || !strings.Contains(state.Failure, "browser") {
		t.Errorf("a sign-in that did not finish lifted the refusal or said nothing: %+v", state)
	}

	broken, askedBroken, logged := service(t, 500, `{"error":"server_error"}`)
	storeChatGPT(t, broken, 5*time.Minute, 20)
	for range 3 {
		broken.Renew()
	}
	if got := askedBroken.Load(); got != 3 {
		t.Errorf("a failure that is no refusal was asked for %d times, want every time (3)", got)
	}
	if broken.Readings()[0].Refused || len(*logged) != 1 || strings.Contains(strings.Join(*logged, ""), "MADE-UP") {
		t.Errorf("a plain failure shows as refused, or is logged %d times, or logs a token: %v", len(*logged), *logged)
	}

	fresh, askedFresh, _ := service(t, 500, "")
	storeChatGPT(t, fresh, 55*time.Minute, 20) // above 50 minutes: nothing to renew
	fresh.Renew()
	if askedFresh.Load() != 0 {
		t.Error("a token with 55 minutes left was renewed")
	}
}

// signInChatGPTAndWait presses the ChatGPT sign-in and waits for it to end.
func (s *Service) signInChatGPTAndWait(t *testing.T) {
	t.Helper()
	ended := make(chan struct{}, 1)
	s.Changed = func() {
		if !s.Readings()[0].Waiting {
			ended <- struct{}{}
		}
	}
	if !s.SignIn(ChatGPT) {
		t.Fatal("the sign-in did not start")
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the sign-in did not end")
	}
}

// A Claude sign-in that does not give a token keeps the old one and says why in words that hold none of what the program printed.
func TestAClaudeSignInThatFailsKeepsTheOldTokenAndShowsNoOutput(t *testing.T) {
	cases := []struct {
		name   string
		run    Runner
		wait   time.Duration
		want   string
		stored string
	}{
		{"saved", func(context.Context) ([]byte, error) {
			return []byte("\x1b[1mCreated\x1b[0m\r\n" + newClaude + "\r\n"), nil
		}, 0, "", newClaude},
		{"error after the token", func(context.Context) ([]byte, error) { return []byte(newClaude), errors.New("exit 1") }, 0, "error", oldClaude},
		{"no token", func(context.Context) ([]byte, error) { return []byte("SECRET-LOOKING-OUTPUT"), nil }, 0, "without a token", oldClaude},
		{"not installed", func(context.Context) ([]byte, error) { return nil, errNoClaude }, 0, "isn't installed", oldClaude},
		{"too long", func(ctx context.Context) ([]byte, error) { <-ctx.Done(); return []byte(newClaude), ctx.Err() }, 20 * time.Millisecond, "stopped", oldClaude},
	}
	for _, c := range cases {
		s, _, _ := service(t, 500, "")
		storeClaude(t, s, oldClaude)
		s.RunClaude = c.run
		if c.wait != 0 {
			s.ClaudeWait = c.wait
		}
		said := s.signInClaude()
		if !strings.Contains(said, c.want) || strings.Contains(said, "sk-ant") || strings.Contains(said, "SECRET") {
			t.Errorf("%s: said %q, want it to hold %q and none of the output", c.name, said, c.want)
		}
		if got := claudeOn(t, s); got != c.stored {
			t.Errorf("%s: the stored token is %q, want %q", c.name, got, c.stored)
		}
	}
}

// A press starts the sign-in apart from the window: it shows as waiting, a second press does not start another, and the end shows
// the login.
func TestASignInRunsApartAndAPressWhileItRunsStartsNoSecondOne(t *testing.T) {
	s, _, _ := service(t, 500, "")
	release, started := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	s.RunClaude = func(context.Context) ([]byte, error) {
		runs.Add(1)
		close(started)
		<-release
		return []byte(newClaude), nil
	}
	var changes atomic.Int32
	done := make(chan struct{})
	s.Changed = func() {
		if changes.Add(1) == 2 {
			close(done)
		}
	}
	if !s.SignIn(Claude) {
		t.Fatal("the sign-in did not start")
	}
	<-started
	if state := s.Readings()[1]; !state.Waiting || state.SignedIn || s.SignIn(Claude) || s.SignIn("other") {
		t.Errorf("while it runs: %+v", state)
	}
	close(release)
	<-done
	if state := s.Readings()[1]; state.Waiting || !state.SignedIn || state.Failure != "" || runs.Load() != 1 {
		t.Errorf("after it ended: %+v after %d runs", state, runs.Load())
	}
	if want := at.Add(claudeLifetime); !s.Readings()[1].Ends.Equal(want) {
		t.Errorf("the Claude login ends %v, want %v", s.Readings()[1].Ends, want)
	}
}

// The token is read from output as a terminal writes it, and the program runs without the variables that name another login.
func TestTheTokenIsReadFromTerminalOutputAndTheEnvironmentLosesItsLoginVariables(t *testing.T) {
	if got := claudeToken([]byte("a sk-ant-short\r\n\x1b[32m" + newClaude + "\x1b[0m\r\nUse it as sk-ant-... in your shell")); got != newClaude {
		t.Errorf("token %q", got)
	}
	if claudeToken([]byte("nothing to see")) != "" {
		t.Error("a token from no output")
	}
	kept := cleanEnv([]string{"PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=x", "anthropic_api_key=y", "ANTHROPIC_BASE_URL=z", "HOME=/h"})
	if strings.Join(kept, " ") != "PATH=/bin HOME=/h" {
		t.Errorf("environment %v", kept)
	}
}

// The logins read as what is stored: nothing, a damaged file, then a login.
func TestTheLoginsReadAsWhatIsStored(t *testing.T) {
	s, _, _ := service(t, 500, "")
	if r := s.Readings(); r[0].SignedIn || r[1].SignedIn || r[0].Unreadable || r[1].Unreadable {
		t.Errorf("nothing stored reads as %+v", r)
	}
	for _, name := range []string{"chatgpt.json", "claude.json"} {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte("{broken"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r := s.Readings(); r[0].SignedIn || r[1].SignedIn || r[0].Unreadable || r[1].Unreadable {
		t.Errorf("damaged files read as %+v", r)
	}
	storeChatGPT(t, s, time.Hour, 2)
	storeClaude(t, s, oldClaude)
	r := s.Readings()
	if !r[0].SignedIn || !r[0].Ends.Equal(at.Add(48*time.Hour)) || !r[1].SignedIn || r[0].Refused {
		t.Errorf("stored logins read as %+v", r)
	}
	if info, err := os.Stat(filepath.Join(s.Dir, "claude.json")); err != nil || (os.PathSeparator == '/' && info.Mode().Perm()&0o077 != 0) {
		t.Errorf("claude.json is not owner-only: %v %v", info, err)
	}
}

// The samples in internal/monitor/formats are the login files in today's names and formats: another program reads and writes the same
// folder.
func TestTheSamplesOfTheLoginFilesAreWhatTheCodeWrites(t *testing.T) {
	s, _, _ := service(t, 500, "")
	saved := chatgpttoken.Record{ClientID: "client-made-up", HostID: "urn:uuid:00000000-0000-4000-8000-000000000000", Subject: "subject-made-up", Email: "owner@example.com",
		AccessToken: "made-up-access-token", RefreshToken: "made-up-refresh-token", Scopes: []string{"openid", "offline_access", "chatgpt.tokens.use.direct"},
		ExpiresAt: at.Add(time.Hour).Unix(), RefreshExpiresAt: at.Add(30 * 24 * time.Hour).Unix(), SavedAt: at.Unix()}
	chatgpt, _ := json.MarshalIndent(saved, "", " ")
	storeClaude(t, s, "sk-ant-oat01-made-up-sample-token-0000000000000000000000000000")
	claude, err := os.ReadFile(filepath.Join(s.Dir, "claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]byte{"chatgpt.json": chatgpt, "claude.json": claude} {
		if want := formats.Sample(t, name); want != string(got) {
			t.Errorf("%s is not what the code writes: it is the format another program reads", name)
		}
	}
}

func TestAPodsTokenComesFromTheOneManagerAndARefusalAsksOpenAINoMore(t *testing.T) {
	good, asked, _ := service(t, 400, `{"error":"invalid_grant"}`)
	storeChatGPT(t, good, 55*time.Minute, 20)
	if token, err := good.Token(45 * time.Minute); err != nil || token != chatgptAccess || asked.Load() != 0 {
		t.Errorf("a token with 55 minutes left is given as it is: %v %v", err, asked.Load())
	}
	refused, asked, _ := service(t, 400, `{"error":"invalid_grant"}`)
	storeChatGPT(t, refused, 5*time.Minute, 20)
	for range 3 {
		if token, err := refused.Token(45 * time.Minute); token != "" || err == nil {
			t.Errorf("a refused login gives a token: %q %v", token, err)
		}
	}
	if asked.Load() != 1 || !refused.Readings()[0].Refused {
		t.Errorf("OpenAI was asked %d times, want once, and the warning is the vault's", asked.Load())
	}
}

// The other program of the next test: a second process of the same binary, which renews the login folder the first names. It does nothing
// in an ordinary run.
func TestOtherProgramRenewsTheFolder(t *testing.T) {
	dir, endpoint := os.Getenv("LOGINS_TEST_FOLDER"), os.Getenv("LOGINS_TEST_ENDPOINT")
	if dir == "" {
		t.Skip("only the other program of a two-program test runs this")
	}
	s := New(dir, nil)
	s.Now, s.ChatGPT.Now = func() time.Time { return at }, func() time.Time { return at }
	s.ChatGPT.Endpoints = chatgpttoken.Endpoints{Token: endpoint}
	s.Renew()
}

// Two programs on one login folder (this Monitor and another that uses the same folder) renewing at the same moment make one renewal: OpenAI
// takes each refresh token once, so a second renewal on the old one would be refused and the login lost. The lock file is what holds two
// processes to it, so the second program is a process.
func TestTwoProgramsRenewingOneLoginFolderAtOnceMakeOneRenewalAndKeepTheLoginValid(t *testing.T) {
	var asked atomic.Int32
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if asked.Add(1) > 1 || r.PostForm.Get("refresh_token") != chatgptRefresh {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		time.Sleep(500 * time.Millisecond) // the other program arrives while this renewal is on its way
		_, _ = w.Write([]byte(`{"access_token":"NEW-MADE-UP-ACCESS","refresh_token":"NEW-MADE-UP-REFRESH","expires_in":3600}`))
	}))
	t.Cleanup(openai.Close)
	first, _, _ := service(t, 200, "")
	first.ChatGPT.Endpoints = chatgpttoken.Endpoints{Token: openai.URL + "/token"}
	storeChatGPT(t, first, 5*time.Minute, 20)

	other := exec.Command(os.Args[0], "-test.run=^TestOtherProgramRenewsTheFolder$")
	other.Env = append(os.Environ(), "LOGINS_TEST_FOLDER="+first.Dir, "LOGINS_TEST_ENDPOINT="+openai.URL+"/token")
	var output strings.Builder
	other.Stdout, other.Stderr = &output, &output
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	first.Renew()
	if err := other.Wait(); err != nil {
		t.Fatalf("the other program failed: %v\n%s", err, output.String())
	}

	if asked.Load() != 1 {
		t.Errorf("OpenAI was asked %d times, want one renewal", asked.Load())
	}
	if token, err := first.Token(45 * time.Minute); err != nil || token != "NEW-MADE-UP-ACCESS" {
		t.Errorf("the token after the renewal: %v", err)
	}
	if r := first.Readings()[0]; !r.SignedIn || r.Refused {
		t.Errorf("the login reads as %+v", r)
	}
}
