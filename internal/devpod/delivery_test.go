package devpod_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

const (
	chatgptCanary = "chatgpt-canary-7f3a91"
	claudeCanary  = "claude-canary-52bd08"
	paidCanary    = "paid-canary-c41e66"
	receiver      = "/usr/local/bin/pod-login"
)

var canaries = []string{chatgptCanary, claudeCanary, paidCanary}

// login is a rig with the machine's model logins: a stub Monitor (the answer), a stub OpenAI (the handler), the files of a
// machine, and the suite release holding pod-login.
type login struct {
	*rig
	dir    string
	openai atomic.Int32
	deps   devpod.Deps
}

func newLogin(t *testing.T, answer modellogin.Answer, openai http.HandlerFunc) *login {
	t.Helper()
	l := &login{rig: newRig(), dir: t.TempDir()}
	write := func(name, text string) string {
		p := filepath.Join(l.dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.openai.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+chatgptCanary {
			t.Errorf("OpenAI was asked with the wrong token")
		}
		openai(w, r)
	}))
	t.Cleanup(srv.Close)
	src := &modellogin.Source{
		AskRaw: func(context.Context) (modellogin.Answer, error) { return answer, nil },
		Check: func(ctx context.Context, token string) (modellogin.Verdict, error) {
			return modellogin.Check(ctx, srv.Client(), srv.URL, "check-model", token)
		},
		Switch: modellogin.SwitchFile{Path: filepath.Join(l.dir, "switch.json")},
	}
	l.cfg.SSHKeyFile = filepath.Join(l.dir, "key")
	l.cfg.FeedDir = filepath.Join(l.dir, "feeds")
	l.cfg.KnownHostsFile = filepath.Join(l.dir, "known_hosts")
	l.cfg.PaidKeyFile, l.cfg.PaidKeyName = write("paid.env", "PAID_NAME="+paidCanary+"\n"), "PAID_NAME"
	l.cfg.ModelLogin = &config.ModelLogin{Model: "check-model", ClaudeTokenFile: write("claude.json", `{"token":"`+claudeCanary+`"}`)}
	l.cfg.Session = &config.Session{ModelFile: "/home/agent/.config/model.env"}
	binary := []byte("pod-login-binary")
	url, _ := releases(t, binary, sum(binary), "pod-login")
	l.pod.on = func(c call) (int, string, error) {
		if c.command == "uname -m" {
			return 0, "x86_64\n", nil
		}
		if c.command == receiver {
			return 0, "pi: written\nopencode: created\n", nil
		}
		return 0, "", nil
	}
	l.deps = l.rig.deps()
	l.deps.Model, l.deps.Suite, l.deps.ReleasesURL = src, suiteTag, url
	return l
}

func (l *login) bring(harness string) (devpod.Up, error) {
	return devpod.Bring(context.Background(), l.deps, l.cfg, devpod.UpRequest{Plan: "p1", Harness: harness, PublicKey: callerKey})
}

func completed(w http.ResponseWriter, _ *http.Request) {
	w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
}

func limit(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusTooManyRequests)
	w.Write([]byte(`{"error":{"code":"` + modellogin.LimitCode + `"}}`))
}

// pushes are the payloads put to pod-login, as the work user: its command line is the program alone.
func (l *login) pushes() []map[string]string {
	var out []map[string]string
	for _, c := range l.pod.with(func(c call) bool { return c.role == devpod.AsWork && c.command == receiver }) {
		var p map[string]string
		if err := json.Unmarshal(c.stdin, &p); err != nil {
			panic(err)
		}
		out = append(out, p)
	}
	return out
}

func (l *login) record(t *testing.T) (string, bool) {
	data, err := os.ReadFile(filepath.Join(l.cfg.FeedDir, "dev_pod_feed-dev-pod-1.json"))
	return string(data), err == nil
}

// noCanary is claim 2: no token is in a command (every argument), an error, the result or a record; the only places one
// goes are the inputs that carry it to the pod.
func (l *login) noCanary(t *testing.T, up devpod.Up, err error) {
	t.Helper()
	shown, _ := json.Marshal(up)
	texts := map[string]string{"result": string(shown)}
	if err != nil {
		texts["error"] = err.Error()
	}
	if rec, ok := l.record(t); ok {
		texts["record"] = rec
	}
	for i, c := range l.pod.calls {
		texts["command "+string(rune('a'+i%26))+": "+c.command] = c.command
	}
	for where, text := range texts {
		for _, canary := range canaries {
			if strings.Contains(text, canary) {
				t.Errorf("%s holds a token: %s", where, text)
			}
		}
	}
}

// Claims 1 and 5 for the subscription: the route is OpenAI's one answer, the model file holds Claude's token alone, pod-login
// is placed, the own login is pushed before the session starts and the record is written after that push, in the Monitor's
// field order; the other harness's database and second push come after the session.
func TestTheSubscriptionRouteDeliversTheLoginsAndWritesTheFeedRecord(t *testing.T) {
	l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
	var started atomic.Int32
	l.deps.Start = func(context.Context, devpod.Up) error {
		started.Add(1)
		if _, ok := l.record(t); !ok || len(l.pushes()) != 1 {
			t.Error("the session started before the first push and the record")
		}
		return nil
	}
	up, err := l.bring("opencode")
	if err != nil {
		t.Fatal(err)
	}
	if l.openai.Load() != 1 || started.Load() != 1 {
		t.Errorf("OpenAI was asked %d times, the session started %d times", l.openai.Load(), started.Load())
	}
	model := l.pod.with(func(c call) bool { return c.command == "upload /home/agent/.config/model.env" })
	if len(model) != 1 || string(model[0].stdin) != "CLAUDE_CODE_OAUTH_TOKEN="+claudeCanary+"\n" || !has(l.pod.calls, devpod.AsPool, "chmod 600 '/home/agent/.config/model.env'") {
		t.Errorf("the model file is %+v", model)
	}
	if len(l.pod.with(func(c call) bool { return c.command == "upload "+receiver })) != 1 {
		t.Error("pod-login was not placed")
	}
	got := l.pushes()
	if len(got) != 1 || got[0]["harness"] != "opencode" || got[0]["access"] != chatgptCanary {
		t.Errorf("the pushes are %v", got)
	}
	if !has(l.pod.calls, devpod.AsWork, receiver+" prepare-opencode") {
		t.Error("OpenCode's database was not prepared for the push")
	}
	rec, ok := l.record(t)
	want := `{
 "name": "dev-pod-1",
 "address": "203.0.113.5",
 "port": 22022,
 "user": "agent",
 "harness": "opencode",
 "key_file": ` + jsonString(l.cfg.SSHKeyFile) + `,
 "known_hosts": ` + jsonString(l.cfg.KnownHostsFile) + `,
 "receiver": "` + receiver + `"
}
`
	if !ok || rec != want {
		t.Errorf("the record is %q, want %q", rec, want)
	}
	pinned, _ := os.ReadFile(l.cfg.KnownHostsFile)
	if string(pinned) != "[203.0.113.5]:22022 ssh-ed25519 AAAAhost\n" || up.KnownHosts != l.cfg.KnownHostsFile {
		t.Errorf("the host key is not pinned: %q", pinned)
	}
	l.noCanary(t, up, err)
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// Claim 1: a login OpenAI refuses rents nothing, names OpenAI's code and message and never the token; and the paid key
// is the route only when the subscription is at its limit and the Monitor's switch is on (never a pod-login push, never a record).
func TestARefusedLoginRentsNothingAndThePaidKeyIsTheRouteOnlyWhenTheSwitchIsOn(t *testing.T) {
	t.Run("OpenAI refuses it", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary, UsePaidKey: true}, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"code":"model_not_found","message":"no model for ` + chatgptCanary + `"}}`))
		})
		up, err := l.bring("opencode")
		if err == nil || !strings.Contains(err.Error(), "model_not_found") || strings.Contains(err.Error(), chatgptCanary) {
			t.Errorf("the refusal is %v", err)
		}
		if len(l.pool.requests) != 0 || len(l.pod.calls) != 0 {
			t.Errorf("a refused login rented a pod: %d requests, %d calls", len(l.pool.requests), len(l.pod.calls))
		}
		l.noCanary(t, up, err)
	})
	t.Run("the limit with the switch on is the paid key", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary, UsePaidKey: true}, limit)
		up, err := l.bring("opencode")
		if err != nil {
			t.Fatal(err)
		}
		model := l.pod.with(func(c call) bool { return c.command == "upload /home/agent/.config/model.env" })
		if len(model) != 1 || string(model[0].stdin) != "CLAUDE_CODE_OAUTH_TOKEN="+claudeCanary+"\nOPENAI_API_KEY="+paidCanary+"\n" {
			t.Errorf("the model file is %+v", model)
		}
		if _, ok := l.record(t); ok || len(l.pushes()) != 0 || len(l.pod.with(func(c call) bool { return c.command == "upload "+receiver })) != 0 {
			t.Error("a paid-key pod got a record, a push or pod-login")
		}
		l.noCanary(t, up, err)
	})
	t.Run("the limit with the switch off refuses", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, limit)
		_, err := l.bring("opencode")
		if err == nil || len(l.pool.requests) != 0 {
			t.Errorf("err %v, %d requests", err, len(l.pool.requests))
		}
	})
}

// Claims 3 and 6: a Claude pod asks OpenAI nothing and is never given the paid key, reads Claude's token from the named
// file alone, and its record says opencode; the Monitor's token goes on, unchecked, as the second push.
func TestAClaudePodAsksOpenAINothingAndNeverGetsThePaidKey(t *testing.T) {
	l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary, UsePaidKey: true}, func(http.ResponseWriter, *http.Request) {})
	up, err := l.bring("claude")
	if err != nil {
		t.Fatal(err)
	}
	model := l.pod.with(func(c call) bool { return c.command == "upload /home/agent/.config/model.env" })
	if l.openai.Load() != 0 || len(model) != 1 || strings.Contains(string(model[0].stdin), paidCanary) {
		t.Errorf("OpenAI was asked %d times; the model file is %+v", l.openai.Load(), model)
	}
	got := l.pushes()
	rec, ok := l.record(t)
	if len(got) != 1 || got[0]["harness"] != "opencode" || got[0]["access"] != chatgptCanary || !ok || !strings.Contains(rec, `"harness": "opencode"`) {
		t.Errorf("pushes %v, record %q", got, rec)
	}
	l.noCanary(t, up, err)
}

// Claims 4, 5 and 7: a first push that fails starts no session, keeps the pod and leaves no record, and its error holds no
// token even when the pod prints it; a second push that fails is one line; a session that fails to start leaves the record
// and the pod; drop removes the record.
func TestAFailedFirstPushKeepsThePodAndAFailedSessionStartKeepsTheRecord(t *testing.T) {
	t.Run("the first push", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
		l.pod.on = func(c call) (int, string, error) {
			switch {
			case c.command == "uname -m":
				return 0, "x86_64\n", nil
			case c.command == receiver:
				return 1, "pod-login: cannot write " + chatgptCanary, nil
			}
			return 0, "", nil
		}
		started := false
		l.deps.Start = func(context.Context, devpod.Up) error { started = true; return nil }
		up, err := l.bring("opencode")
		var kept devpod.Kept
		if !errors.As(err, &kept) || kept.Up.Name != "dev-pod-1" || up.Name != "dev-pod-1" || started {
			t.Fatalf("err %v, started %v", err, started)
		}
		if _, ok := l.record(t); ok || len(l.pool.releases) != 0 || len(l.state) != 1 {
			t.Errorf("the pod was not kept as it was: %d releases, state %v", len(l.pool.releases), l.state)
		}
		l.noCanary(t, up, err)
	})
	t.Run("the second push", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
		pushes := 0
		on := l.pod.on
		l.pod.on = func(c call) (int, string, error) {
			if c.command == receiver {
				if pushes++; pushes == 1 {
					return 1, "pod-login: down " + chatgptCanary, nil
				}
			}
			return on(c)
		}
		up, err := l.bring("claude")
		if err != nil || len(up.Warnings) != 1 || !strings.Contains(up.Warnings[0], "second ChatGPT login push") {
			t.Fatalf("err %v, warnings %v", err, up.Warnings)
		}
		l.noCanary(t, up, err)
	})
	t.Run("the session does not start", func(t *testing.T) {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
		l.deps.Start = func(context.Context, devpod.Up) error { return errors.New("no tmux, for " + chatgptCanary) }
		up, err := l.bring("opencode")
		var kept devpod.Kept
		if !errors.As(err, &kept) || strings.Contains(err.Error(), chatgptCanary) {
			t.Fatalf("err %v", err)
		}
		if _, ok := l.record(t); !ok || len(l.pool.releases) != 0 {
			t.Error("the record or the pod is gone")
		}
		l.noCanary(t, up, err)
		if _, err := devpod.Drop(context.Background(), l.deps, l.cfg, "dev-pod-1", true); err != nil {
			t.Fatal(err)
		}
		if _, ok := l.record(t); ok {
			t.Error("drop left the feed record")
		}
	})
}

// OpenSSH looks a port-22 host up by its bare name: "[host]:22" is never matched, so an ssh line holding its host to the file would find no key.
func TestAPortTwentyTwoHostIsPinnedByItsBareNameReplacingTheBracketedForm(t *testing.T) {
	file := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(file, []byte("[203.0.113.5]:22 ssh-ed25519 AAAAold\n[203.0.113.5]:2222 ssh-ed25519 AAAAother\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := devpod.PinHostKey(file, "203.0.113.5", 22, "ssh-ed25519 AAAAnew comment"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	if want := "[203.0.113.5]:2222 ssh-ed25519 AAAAother\n203.0.113.5 ssh-ed25519 AAAAnew\n"; string(got) != want {
		t.Errorf("known_hosts is %q, want %q", got, want)
	}
}

// Pins from several runs at once all end up in the file, and no lock or temporary file is left.
func TestConcurrentPinsAllReachTheKnownHostsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "known_hosts")
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- devpod.PinHostKey(file, fmt.Sprintf("203.0.113.%d", i+1), 2222, "ssh-ed25519 AAAA"+fmt.Sprint(i))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(file)
	for i := 0; i < n; i++ {
		if !strings.Contains(string(data), fmt.Sprintf("[203.0.113.%d]:2222 ssh-ed25519 AAAA%d\n", i+1, i)) {
			t.Errorf("pin %d is missing from %q", i, data)
		}
	}
	if left, _ := filepath.Glob(file + ".*"); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A Claude pod with [model_login] and no token (or no model file to put it in) is refused before anything is rented, naming
// the file or key, never a value; an opencode pod without the token is still brought up.
func TestAClaudePodWithoutItsTokenIsRefusedBeforeRenting(t *testing.T) {
	missing := func(l *login) { l.cfg.ModelLogin.ClaudeTokenFile = filepath.Join(l.dir, "nothing.json") }
	noFile := func(l *login) { l.cfg.Session = nil }
	for name, tc := range map[string]struct {
		change func(*login)
		want   string
	}{"no token file": {missing, "cannot be read"}, "no model file": {noFile, "model_file"}} {
		l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
		tc.change(l)
		_, err := l.bring("claude")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), claudeCanary) {
			t.Errorf("%s: %v", name, err)
		}
		if len(l.pool.requests) != 0 || len(l.pod.calls) != 0 {
			t.Errorf("%s rented: %d requests, %d calls", name, len(l.pool.requests), len(l.pod.calls))
		}
	}
	l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
	missing(l)
	if _, err := l.bring("opencode"); err != nil {
		t.Errorf("an opencode pod: %v", err)
	}
}

// A receiver that says it wrote nothing ("no database yet") is not a delivered login: the OpenCode session does not start.
func TestAnOpenCodePushThatWroteNothingIsNotDeliveredAndKeepsThePod(t *testing.T) {
	l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
	l.pod.on = func(c call) (int, string, error) {
		switch c.command {
		case "uname -m":
			return 0, "x86_64\n", nil
		case receiver:
			return 0, "opencode: no database yet\n", nil
		}
		return 0, "", nil
	}
	started := false
	l.deps.Start = func(context.Context, devpod.Up) error { started = true; return nil }
	_, err := l.bring("opencode")
	var kept devpod.Kept
	if started || !errors.As(err, &kept) {
		t.Errorf("the receiver wrote no login, but started=%t, error=%v", started, err)
	}
}

// A Claude pod kept after its session failed to start has a feed record, so OpenCode's login store is prepared for the
// renewals that record asks for.
func TestAKeptClaudePodHasItsOpenCodeStorePrepared(t *testing.T) {
	l := newLogin(t, modellogin.Answer{V: 1, Token: chatgptCanary}, completed)
	l.deps.Start = func(context.Context, devpod.Up) error { return errors.New("tab did not open") }
	_, err := l.bring("claude")
	var kept devpod.Kept
	if !errors.As(err, &kept) {
		t.Fatalf("want a kept pod: %v", err)
	}
	if _, ok := l.record(t); !ok || !has(l.pod.calls, devpod.AsWork, receiver+" prepare-opencode") {
		t.Errorf("the feed record exists but OpenCode's store was not prepared")
	}
}
