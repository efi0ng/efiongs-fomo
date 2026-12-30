package run_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

const (
	paidSentinel = "SENTINEL-paid-0010"
	subA         = "SENTINEL-sub-A-0011"
	subB         = "SENTINEL-sub-B-0012"
	subC         = "SENTINEL-sub-C-0013"
	limitMsg     = `{"error":{"code":"` + modellogin.LimitCode + `","message":"limit"}}`
)

// loginRig is a rig whose model comes from a stub Monitor (answers in turn, the last one repeating) and a stub OpenAI.
type loginRig struct {
	*rig
	mu      sync.Mutex
	answers []modellogin.Answer
	asks    int
	noReply error // when set, nobody answers
	openai  *httptest.Server
	checks  int
	switchF modellogin.SwitchFile
}

// newLoginRig answers the check with the given status and body (200 and a completed stream when body is "").
func newLoginRig(t *testing.T, status int, body string, answers ...modellogin.Answer) *loginRig {
	t.Helper()
	l := &loginRig{rig: newRig(t), answers: answers, switchF: modellogin.SwitchFile{Path: filepath.Join(t.TempDir(), "switch.json")}}
	l.openai = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		l.mu.Lock()
		l.checks++
		l.mu.Unlock()
		buf := make([]byte, 4096)
		n, _ := req.Body.Read(buf)
		if strings.Contains(string(buf[:n]), "max_output_tokens") || !strings.Contains(string(buf[:n]), `"stream":true`) || !strings.Contains(string(buf[:n]), `"store":false`) {
			t.Errorf("the check's body is not the token-sharing shape: %s", buf[:n])
		}
		if status != 200 {
			w.WriteHeader(status)
			fmt.Fprint(w, strings.ReplaceAll(body, "TOKEN", strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")))
			return
		}
		fmt.Fprint(w, "event: response.created\ndata: {\"type\":\"response.created\"}\n\n")
		if body != "" {
			fmt.Fprint(w, "data: "+body+"\n\n") // a stream that ends otherwise than completed
			return
		}
		fmt.Fprint(w, "data: {\"type\":\"response.completed\"}\n\n")
	}))
	t.Cleanup(l.openai.Close)
	l.job.Config.ModelLogin.Subject = modellogin.Subject
	l.job.ModelKey = ""
	return l
}

func (l *loginRig) deps() run.Deps {
	d := l.rig.deps()
	d.Model = &modellogin.Source{
		AskRaw: func(context.Context) (modellogin.Answer, error) {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.asks++
			if l.noReply != nil {
				return modellogin.Answer{}, l.noReply
			}
			a := l.answers[min(l.asks, len(l.answers))-1]
			a.V = modellogin.ProtocolVersion
			return a, nil
		},
		Check: func(ctx context.Context, token string) (modellogin.Verdict, error) {
			return modellogin.Check(ctx, l.openai.Client(), l.openai.URL, "model-1", token)
		},
		Switch: l.switchF,
	}
	return d
}

func (l *loginRig) run() (int, string) {
	l.t.Helper()
	code := run.Run(context.Background(), l.deps(), l.job)
	return code, l.output()
}

func (l *loginRig) modelFileUploads() []string {
	var got []string
	for _, u := range l.pod.uploadLog {
		if i := strings.Index(u, "/keys/model_key="); i >= 0 {
			got = append(got, u[i+len("/keys/model_key="):])
		}
	}
	return got
}

// Claims 1 and 8: the subscription is taken when the check passes; the paid key only when the subscription is unavailable
// (no token, a 401, the plan's limit), the owner's switch is on and the key is held; any other answer is "not run", exit 3,
// with nothing leased. A subscription run needs no paid key.
func TestTheRouteIsTheSubscriptionAndThePaidKeyOnlyWhenItIsUnavailableTheSwitchIsOnAndTheKeyIsHeld(t *testing.T) {
	tok := func(on bool) modellogin.Answer { return modellogin.Answer{Token: subA, UsePaidKey: on} }
	none := func(on bool) modellogin.Answer {
		return modellogin.Answer{Reason: "no ChatGPT login is stored", UsePaidKey: on}
	}
	for _, c := range []struct {
		name         string
		status       int
		body         string
		answer       modellogin.Answer
		key          string
		route        string // "" is a refusal
		refusalWords string
	}{
		{"the check passes, no paid key held", 200, "", tok(false), "", "subscription", ""},
		{"the check passes, the switch on and a key held: still the subscription", 200, "", tok(true), paidSentinel, "subscription", ""},
		{"no token, switch on, key held", 200, "", none(true), paidSentinel, "paid", ""},
		{"a 401, switch on, key held", 401, `{}`, tok(true), paidSentinel, "paid", ""},
		{"the plan's limit as a 429, switch on, key held", 429, limitMsg, tok(true), paidSentinel, "paid", ""},
		{"the plan's limit as a failed stream, switch on, key held", 200, `{"type":"response.failed","response":{"error":{"code":"` + modellogin.LimitCode + `"}}}`, tok(true), paidSentinel, "paid", ""},
		{"no token, switch off", 200, "", none(false), paidSentinel, "", "open the Monitor and sign in"},
		{"a 401, switch off", 401, `{}`, tok(false), paidSentinel, "", "OpenAI refuses"},
		{"the limit, switch off", 429, limitMsg, tok(false), paidSentinel, "", "turn on the paid-key setting"},
		{"the limit, switch on, no key held", 429, limitMsg, tok(true), "", "", "no paid key (MODEL_KEY)"},
		{"another code, switch on and a key held", 400, `{"error":{"code":"bad_request","message":"no good TOKEN"}}`, tok(true), paidSentinel, "", "bad_request: no good <token>"},
		{"a stream cut off, switch on and a key held", 200, `{"type":"response.in_progress"}`, tok(true), paidSentinel, "", "ended before it completed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLoginRig(t, c.status, c.body, c.answer)
			l.job.ModelKey = c.key
			code, said := l.run()
			if c.route == "" {
				if code != run.ExitRefused || len(l.pool.requests) != 0 || !strings.Contains(said, "review: not run (") || !strings.Contains(said, c.refusalWords) {
					t.Fatalf("exit %d, requests %d: %s", code, len(l.pool.requests), said)
				}
				return
			}
			if code != run.ExitRan {
				t.Fatalf("exit %d: %s", code, said)
			}
			res := l.result()
			want := subA
			if c.route == "paid" {
				want = paidSentinel
			}
			if res.ModelRoute != c.route || l.pool.released.Ran.Route != c.route {
				t.Fatalf("the result says %q and the lease's record %q, want %s", res.ModelRoute, l.pool.released.Ran.Route, c.route)
			}
			if got := l.modelFileUploads(); len(got) == 0 || got[0] != want {
				t.Fatalf("the model file held %v, want %s first", got, want)
			}
			if !regexp.MustCompile(`REVIEW_MODEL_ROUTE=['\\]*` + c.route).MatchString(strings.Join(l.pod.cmds, "\n")) {
				t.Fatal("the commands are not told the route")
			}
		})
	}
	// a caller that grants the key (`--model-key-secret`) has the refusal name its secret, not the config's variable
	l := newLoginRig(t, 429, limitMsg, tok(true))
	l.job.ModelKey, l.job.ModelKeyName = "", "GRANTED_KEY"
	if code, said := l.run(); code != run.ExitRefused || !strings.Contains(said, "no paid key (GRANTED_KEY)") || strings.Contains(said, "MODEL_KEY)") {
		t.Fatalf("a granted name: exit %d: %s", code, said)
	}
}

// Claim 2 and 4 (the pass side): the login is asked for before the lease and again before each pass, each pass reads the
// new token, and a limit at the triage pass stops that pass without the paid key; a limit at the writer pass stops the run
// the same way.
func TestTheLoginIsAskedAgainBeforeEachPassAndALaterLimitNeverMovesToThePaidKey(t *testing.T) {
	failing := "=== short test summary info ===\nFAILED t::bug - assert\n=== 1 failed, 1 passed in 1.00s ===\n"
	limited := `{"type":"error","error":{"type":"provider.chatgpt-limit","message":"usage limit"}}` + "\n"
	t.Run("a limit at the triage pass", func(t *testing.T) {
		l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true}, modellogin.Answer{Token: subB, UsePaidKey: true}, modellogin.Answer{Token: subC, UsePaidKey: true})
		l.job.ModelKey = paidSentinel
		l.pod.on["tests"] = exits(1, failing)
		l.pod.on["triage"] = exits(1, limited)
		code, said := l.run()
		res := l.result()
		if code != run.ExitRan || res.ModelRoute != modellogin.Subscription || !strings.Contains(res.Triage.Note, "does not move to the paid key") {
			t.Fatalf("exit %d, route %q, note %q: %s", code, res.ModelRoute, res.Triage.Note, said)
		}
		if got := strings.Join(l.modelFileUploads(), ","); got != strings.Join([]string{subA, subB, subC}, ",") {
			t.Fatalf("the model file was %s, want a new token before each pass", got)
		}
		if l.asks != 3 || l.checks != 1 {
			t.Fatalf("asked %d times and checked %d, want 3 and 1 (before the lease, the writer and the triage)", l.asks, l.checks)
		}
		for _, u := range l.pod.uploadLog {
			if strings.Contains(u, paidSentinel) {
				t.Fatalf("the paid key reached the pod on a subscription run: %s", u)
			}
		}
	})
	t.Run("a limit at the writer pass", func(t *testing.T) {
		l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true})
		l.job.ModelKey = paidSentinel
		l.pod.on["writer"] = exits(1, limited)
		code, _ := l.run()
		res := l.result()
		if code != run.ExitNotRun || res.Ran || !strings.Contains(res.NotRun, "limit was reached at the writer pass") {
			t.Fatalf("exit %d, ran %v, not run %q", code, res.Ran, res.NotRun)
		}
		if l.pod.count("triage") != 0 || strings.Contains(strings.Join(l.pod.uploadLog, "\n"), paidSentinel) {
			t.Fatal("the run moved on to the paid key or to another pass")
		}
	})
}

// Claim: the plan's limit is decided from an error event of the stream, never from the code appearing in a user or tool
// message the model was shown (this plan's own text holds it).
func TestALimitCodeInAMessageIsNoLimitStop(t *testing.T) {
	echoed := "{\"type\":\"message_end\",\"message\":{\"role\":\"user\",\"content\":\"the code is " + modellogin.LimitCode + "\"}}\n" +
		"{\"type\":\"message_end\",\"message\":{\"role\":\"toolResult\",\"content\":\"" + modellogin.LimitCode + "\"}}\n"
	l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true})
	l.job.ModelKey = paidSentinel
	l.pod.on["writer"] = exits(0, echoed)
	code, said := l.run()
	res := l.result()
	if code != run.ExitRan || !res.Ran || strings.Contains(res.NotRun, "limit was reached") {
		t.Fatalf("exit %d, ran %v, not run %q: %s", code, res.Ran, res.NotRun, said)
	}
}

// Claim 3: with no answer a new process uses the last switch value received, from its file; never received is off; the
// file holds no token.
func TestWithNoAnswerTheLastSwitchReceivedCountsAndNeverReceivedIsOff(t *testing.T) {
	l := newLoginRig(t, 401, `{}`, modellogin.Answer{Token: subA, UsePaidKey: true})
	l.job.ModelKey = paidSentinel
	l.noReply = errors.New("timeout")
	if code, said := l.run(); code != run.ExitRefused || len(l.pool.requests) != 0 || !strings.Contains(said, "the Monitor did not answer") {
		t.Fatalf("never received did not count as off: exit %d: %s", code, said)
	}
	l.noReply = nil // the Monitor answers once: a 401, the switch on, so the paid key
	if code, said := l.run(); code != run.ExitRan || l.result().ModelRoute != modellogin.Paid {
		t.Fatalf("exit %d: %s", code, said)
	}
	data, err := os.ReadFile(l.switchF.Path)
	if err != nil || strings.Contains(string(data), "SENTINEL") || !strings.Contains(string(data), `"use_paid_key":true`) {
		t.Fatalf("the switch file is %q (%v)", data, err)
	}
	// a new process: its own rig and source, the same file, and nobody answering
	n := newLoginRig(t, 200, "")
	n.switchF, n.noReply, n.job.ModelKey = l.switchF, errors.New("timeout"), paidSentinel
	if code, said := n.run(); code != run.ExitRan || n.result().ModelRoute != modellogin.Paid {
		t.Fatalf("the last switch received was not used: exit %d: %s", code, said)
	}
	if err := l.switchF.Save(false); err != nil {
		t.Fatal(err)
	}
	m := newLoginRig(t, 200, "")
	m.switchF, m.noReply, m.job.ModelKey = l.switchF, errors.New("timeout"), paidSentinel
	if code, _ := m.run(); code != run.ExitRefused {
		t.Fatalf("a last switch of off was not honoured: exit %d", code)
	}
}

// Claim 4: no token is in the result, the record, a said line, a command line or an error, the OpenAI check's included.
func TestNoTokenIsInAResultRecordLogLineCommandLineOrError(t *testing.T) {
	leak := "the harness printed " + subA + " and " + subB
	l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA}, modellogin.Answer{Token: subB})
	l.pod.on["writer"] = writes(message(0.1, 100), leak+"\n")
	l.pod.record["harness.out"] = []byte(leak)
	if code, said := l.run(); code != run.ExitRan {
		t.Fatalf("exit %d: %s", code, said)
	}
	data, _ := os.ReadFile(l.job.ResultPath)
	kept := []string{string(data), l.output(), strings.Join(l.pod.cmds, "\n")}
	for _, files := range l.pub.files {
		for _, f := range files {
			kept = append(kept, string(f))
		}
	}
	for _, where := range kept {
		if strings.Contains(where, subA) || strings.Contains(where, subB) {
			t.Fatalf("a token is in what is kept, shown or run: %.300s", where)
		}
	}
	r := newLoginRig(t, 400, `{"error":{"code":"bad","message":"TOKEN"}}`, modellogin.Answer{Token: subA, UsePaidKey: true})
	r.job.ModelKey = paidSentinel
	_, said := r.run()
	if strings.Contains(said, subA) || !strings.Contains(said, "<token>") {
		t.Fatalf("the refusal shows the token or does not hide it: %s", said)
	}
}
