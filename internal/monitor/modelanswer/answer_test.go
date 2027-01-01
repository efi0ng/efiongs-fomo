package modelanswer

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/chatgpttoken"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/logins"
)

// Made-up tokens: a test fails when one of them reaches an answer's other fields or a log line.
const (
	access  = "MADE-UP-ACCESS-TOKEN"
	refresh = "MADE-UP-REFRESH-TOKEN"
)

type logbook struct {
	mu    sync.Mutex
	lines []string
}

func (l *logbook) add(s string) { l.mu.Lock(); l.lines = append(l.lines, s); l.mu.Unlock() }
func (l *logbook) all() string  { l.mu.Lock(); defer l.mu.Unlock(); return strings.Join(l.lines, "\n") }

// storeLogin writes a ChatGPT login into a new vault whose access token has life left; openai answers a refresh with status.
func vault(t *testing.T, life time.Duration, status int) (*logins.Service, *atomic.Int32) {
	t.Helper()
	asked := &atomic.Int32{}
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	t.Cleanup(openai.Close)
	s := logins.New(t.TempDir(), nil)
	s.ChatGPT.Endpoints = chatgpttoken.Endpoints{Token: openai.URL + "/token"}
	if life != 0 {
		now := time.Now()
		rec := chatgpttoken.Record{ClientID: "client-1", Subject: "sub-1", AccessToken: access, RefreshToken: refresh,
			ExpiresAt: now.Add(life).Unix(), RefreshExpiresAt: now.Add(24 * time.Hour).Unix(), SavedAt: now.Unix()}
		data, _ := json.Marshal(rec)
		if err := os.WriteFile(filepath.Join(s.Dir, "chatgpt.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s, asked
}

func answerer(s *logins.Service, paid bool, wait time.Duration, book *logbook) *Answerer {
	return &Answerer{Token: s.Token, UsePaidKey: func() bool { return paid }, NoTokenWait: wait, Log: book.add, ReconnectWait: 50 * time.Millisecond}
}

func startBroker(t *testing.T, port int) *server.Server {
	t.Helper()
	s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: port, NoLog: true, NoSigs: true,
		Users: []*server.User{{Username: "monitor", Password: "pw"}}})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	if !s.ReadyForConnections(2 * time.Second) {
		t.Fatal("the in-process broker did not start")
	}
	return s
}

func login(b *server.Server) func() (broker.Login, error) {
	return func() (broker.Login, error) {
		return broker.Login{URL: b.ClientURL(), Sign: brokerlogin.Login{Credentials: brokerlogin.Credentials{User: "monitor", Password: "pw"}}}, nil
	}
}

// serve runs a on the broker until the test ends.
func serve(t *testing.T, a *Answerer, b *server.Server) {
	t.Helper()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { a.Serve(stop, login(b)); close(done) }()
	t.Cleanup(func() { close(stop); <-done })
}

// ask is `review`'s request: {"v":1}, the first answer within wait. The raw bytes come back with the decoded answer.
func ask(t *testing.T, b *server.Server, wait time.Duration) (modellogin.Answer, []byte, error) {
	t.Helper()
	nc, err := nats.Connect(b.ClientURL(), nats.UserInfo("monitor", "pw"))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	msg, err := nc.Request(modellogin.Subject, []byte(`{"v":1}`), wait)
	if err != nil {
		return modellogin.Answer{}, nil, err
	}
	var a modellogin.Answer
	if err := json.Unmarshal(msg.Data, &a); err != nil {
		t.Fatal(err)
	}
	return a, msg.Data, nil
}

// askUntilAnswered asks again until something answers: a subscription needs a moment after the connection (or its return).
func askUntilAnswered(t *testing.T, b *server.Server) (modellogin.Answer, []byte) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if a, raw, err := ask(t, b, 2*time.Second); err == nil {
			return a, raw
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing answered " + modellogin.Subject)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestARequestGetsTheStoredTokenAndTheSwitchInTheFormReviewReads(t *testing.T) {
	s, _ := vault(t, 55*time.Minute, 200)
	book := &logbook{}
	b := startBroker(t, -1)
	defer b.Shutdown()
	serve(t, answerer(s, true, NoTokenWait, book), b)

	got, raw := askUntilAnswered(t, b)
	if got != (modellogin.Answer{V: 1, Token: access, UsePaidKey: true}) {
		t.Fatalf("answer = %+v", got)
	}
	// the README's example: {"v":1,"token":"<access token>","use_paid_key":false}, here with the switch on
	if string(raw) != `{"v":1,"token":"`+access+`","use_paid_key":true}` {
		t.Errorf("wire form = %s", raw)
	}
	if strings.Contains(string(raw), refresh) {
		t.Error("the refresh token is in the answer")
	}
	if log := book.all(); strings.Contains(log, access) || strings.Contains(log, refresh) || log != "models.login: answered with a token" {
		t.Errorf("log = %q", log)
	}
}

func TestNoTokenIsAnsweredWithTheReasonAndASignInNeededRefusalIsNotAskedAgain(t *testing.T) {
	cases := []struct {
		name   string
		life   time.Duration
		status int
		reason string
	}{
		{"nothing stored", 0, 200, "no ChatGPT login is stored"},
		{"refused", -time.Minute, 400, "the ChatGPT login was refused or has lapsed; sign in again in the Factory Monitor"},
		{"lapsed", 10 * time.Minute, 401, "the ChatGPT login was refused or has lapsed; sign in again in the Factory Monitor"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, asked := vault(t, c.life, c.status)
			book := &logbook{}
			for i := 0; i < 2; i++ {
				a := answerer(s, true, 0, book).Answer()
				if a != (modellogin.Answer{V: 1, Reason: c.reason, UsePaidKey: true}) {
					t.Fatalf("answer %d = %+v", i, a)
				}
			}
			if c.life != 0 && asked.Load() != 1 {
				t.Errorf("OpenAI asked %d times; a refusal that needs a sign-in is asked once", asked.Load())
			}
			if log := book.all(); strings.Contains(log, access) || strings.Contains(log, refresh) {
				t.Errorf("log = %q", log)
			}
		})
	}
}

func TestAMonitorWithNoTokenAnswersOnlyAfterTheWaitSoAnotherMonitorsTokenWins(t *testing.T) {
	b := startBroker(t, -1)
	defer b.Shutdown()
	const wait = 700 * time.Millisecond
	none, _ := vault(t, 0, 200)
	serve(t, answerer(none, false, wait, &logbook{}), b)

	start := time.Now()
	got, _ := askUntilAnswered(t, b)
	if got.Token != "" || got.Reason == "" || time.Since(start) < wait {
		t.Fatalf("alone, the no-token Monitor gave %+v after %s", got, time.Since(start))
	}

	holder, _ := vault(t, 55*time.Minute, 200)
	serve(t, answerer(holder, false, wait, &logbook{}), b)
	for i := 0; i < 3; i++ { // the holder's subscription may need a moment; once it is there it wins every time
		start = time.Now()
		got, _ = askUntilAnswered(t, b)
		if got.Token == access && time.Since(start) < wait {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the Monitor holding a token did not answer first: %+v", got)
}

func TestTheAnswererKeepsServingAfterTheBrokerRestarts(t *testing.T) {
	s, _ := vault(t, 55*time.Minute, 200)
	b := startBroker(t, -1)
	serve(t, answerer(s, false, NoTokenWait, &logbook{}), b)
	if got, _ := askUntilAnswered(t, b); got.Token != access {
		t.Fatalf("before the restart: %+v", got)
	}
	number := b.Addr().(*net.TCPAddr).Port
	b.Shutdown()
	b.WaitForShutdown()
	b2 := startBroker(t, number)
	defer b2.Shutdown()
	if got, _ := askUntilAnswered(t, b2); got.Token != access {
		t.Fatalf("after the restart: %+v", got)
	}
}

func TestTheAnswererReadsTheBrokerLoginAgainWhenTheBrokerIsRemadeAtAnotherAddress(t *testing.T) {
	s, _ := vault(t, 55*time.Minute, 200)
	old := startBroker(t, -1)
	remade := startBroker(t, -1)
	defer remade.Shutdown()
	var mu sync.Mutex
	current := old
	a := answerer(s, false, NoTokenWait, &logbook{})
	a.ReconnectTries = 3
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		a.Serve(stop, func() (broker.Login, error) { mu.Lock(); defer mu.Unlock(); return login(current)() })
		close(done)
	}()
	t.Cleanup(func() { close(stop); <-done })
	if got, _ := askUntilAnswered(t, old); got.Token != access {
		t.Fatalf("before the broker was remade: %+v", got)
	}
	mu.Lock()
	current = remade // the CI box was remade: its login and address are replaced
	mu.Unlock()
	old.Shutdown()
	old.WaitForShutdown()
	if got, _ := askUntilAnswered(t, remade); got.Token != access {
		t.Fatalf("after the broker was remade: %+v", got)
	}
}
