package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
	"github.com/nats-io/nats.go"
)

// TestMain lets a test run this very binary as the tool (a real process, as the launcher starts it).
func TestMain(m *testing.M) {
	if os.Getenv("MODEL_USE_TEST_AS_TOOL") == "1" {
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now))
	}
	os.Exit(m.Run())
}

// broker is an in-process broker that keeps what each job reports. Its answer is whatever answer says.
type broker struct {
	url    string
	mu     sync.Mutex
	got    map[string][][]byte // job -> reports in order
	answer func(job string) []byte
}

func newBroker(t *testing.T) *broker {
	t.Helper()
	srv := pooltest.Server(t, "")
	b := &broker{url: srv.ClientURL(), got: map[string][][]byte{}, answer: func(string) []byte { return []byte(`{"ok":true}`) }}
	nc := pooltest.Connect(t, srv)
	_, err := nc.Subscribe("cistore.job.*.report", func(m *nats.Msg) {
		job := strings.Split(m.Subject, ".")[2]
		b.mu.Lock()
		b.got[job] = append(b.got[job], append([]byte(nil), m.Data...))
		answer := b.answer
		b.mu.Unlock()
		if reply := answer(job); reply != nil {
			m.Respond(reply)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *broker) reports(job string) []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for _, data := range b.got[job] {
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			panic(err)
		}
		out = append(out, m)
	}
	return out
}

// tokenFile is a token file for job. The token's signature is the broker's to check; this broker checks nothing.
func (b *broker) tokenFile(t *testing.T, dir, job string) string {
	t.Helper()
	claims, _ := json.Marshal(jobtoken.Claims{Job: job, Kind: "account"})
	file := jobtoken.File{Token: base64.RawURLEncoding.EncodeToString(claims) + ".SECRETSIGNATURE", TSAuthKey: "k", Broker: b.url}
	data, _ := json.Marshal(file)
	path := filepath.Join(dir, job+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var clock = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

// session is a cache entry with use on the day of clock.
func session(id string, last float64) entry { return sessionOn(clock, id, last) }

func sessionOn(at time.Time, id string, last float64) entry {
	day := at.Format(time.DateOnly)
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	idText, _ := json.Marshal(id)
	return entry{"harness": raw(`"pi"`), "id": idText, "folder": raw(`"/w"`), "first": raw("1"), "last": raw(jsonNumber(last)),
		"providers": raw(`{}`), "days": raw(`{"` + day + `":{}}`), "claimed": raw("null"),
		"models": raw(`{}`), "model_days": raw(`{"` + day + `":{}}`)}
}

func jsonNumber(f float64) string { b, _ := json.Marshal(f); return string(b) }

func newReporter(b *broker, tokenFile, cachePath string, read func(sessionsInput) (readResult, error)) (*reporter, *[]string) {
	var lines []string
	return &reporter{
		cache: cachePath, every: time.Minute, exitWithin: 3 * time.Second, readFor: 5 * time.Second, sendFor: 5 * time.Second,
		now: func() time.Time { return clock }, read: read,
		send:  func(ctx context.Context, msg []byte) error { return jobtoken.Send(ctx, tokenFile, "report", msg) },
		notes: &notes{say: func(s string) { lines = append(lines, s) }},
	}, &lines
}

func idsOf(report map[string]any, in ...string) []string {
	var sessions []any
	for _, key := range in {
		if m, ok := report[key].(map[string]any); ok {
			report = m
		}
	}
	sessions, _ = report["sessions"].([]any)
	var ids []string
	for _, s := range sessions {
		ids = append(ids, s.(map[string]any)["id"].(string))
	}
	return ids
}

// Claim 1: a session the other reporter merged while this one read stays in the cache; each session is in a report once,
// with the same id in both jobs' reports.
func TestTwoReportersOnOneCacheLoseNoSession(t *testing.T) {
	b := newBroker(t)
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	aEntered, bEntered := make(chan struct{}), make(chan struct{})
	var once sync.Once
	readA := func(sessionsInput) (readResult, error) {
		close(aEntered)
		select { // without the lock, B reads while A does and one of the two writes over the other
		case <-bEntered:
		case <-time.After(400 * time.Millisecond):
		}
		return readResult{Sessions: []entry{session("a-session", 10)}}, nil
	}
	readB := func(sessionsInput) (readResult, error) {
		once.Do(func() { close(bEntered) })
		return readResult{Sessions: []entry{session("b-session", 20)}}, nil
	}
	ra, _ := newReporter(b, b.tokenFile(t, dir, "factory-a-1"), cachePath, readA)
	rb, _ := newReporter(b, b.tokenFile(t, dir, "factory-b-2"), cachePath, readB)
	var wg sync.WaitGroup
	for _, r := range []*reporter{ra, rb} {
		wg.Add(1)
		go func() { defer wg.Done(); r.cycle(context.Background(), "working", false, 5*time.Second, 5*time.Second) }()
		if r == ra {
			<-aEntered // A holds the lock and is reading when B starts
		}
	}
	wg.Wait()
	// One more cycle each reads nothing new: what the reports hold is what the cache holds.
	for _, r := range []*reporter{ra, rb} {
		r.read = func(sessionsInput) (readResult, error) { return readResult{}, nil }
		r.cycle(context.Background(), "working", false, 5*time.Second, 5*time.Second)
	}
	cached := loadCache(cachePath)
	if len(cached.Sessions) != 2 {
		t.Fatalf("the cache lost a session: %v", cached.Sessions)
	}
	for _, job := range []string{"factory-a-1", "factory-b-2"} {
		reports := b.reports(job)
		if len(reports) != 4 {
			t.Fatalf("%s sent %d messages, want 4", job, len(reports))
		}
		for _, last := range reports[2:] {
			ids := idsOf(last, "body", "account")
			if len(ids) == 0 { // the usage message has its sessions at the top
				ids = idsOf(last)
			}
			if strings.Join(ids, ",") != "a-session,b-session" {
				t.Errorf("%s: %s report holds %v, want each session once", job, last["kind"], ids)
			}
		}
	}
}

// Claims 3 and 5: both messages have the fields the reader outside the Factory takes, and past the limit the oldest
// sessions are left out and the report says so.
func TestReportsHaveTheReadersFieldsAndStayWithinTheLimit(t *testing.T) {
	home := buildHome(t, "account")
	list, _ := prices.Load("")
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC) // the fixture's sessions are of 1 December
	read, err := readSessions(options{home: home, prices: list, now: now}, sessionsInput{})
	if err != nil || len(read.Sessions) == 0 {
		t.Fatalf("fixture read: %v, %d sessions", err, len(read.Sessions))
	}
	entries := entriesOf(merge(loadCache(filepath.Join(t.TempDir(), "none")), read, 1))
	state, err := stateReport(entries, "working", time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	json.Unmarshal([]byte(state), &s)
	body := s["body"].(map[string]any)
	account := body["account"].(map[string]any)
	if s["v"] != 1.0 || s["kind"] != "account" || s["every_s"] != 60.0 || body["state"] != "working" || body["idle_s"] != 0.0 || account["partial"] != false || account["now"] == nil {
		t.Errorf("state envelope: %s", state)
	}
	for _, name := range []string{"harness", "id", "folder", "first", "last", "providers", "days"} {
		if _, ok := account["sessions"].([]any)[0].(map[string]any)[name]; !ok {
			t.Errorf("state session lacks %q: %s", name, state)
		}
	}
	usage, _ := usageReport(entries, true, now)
	var u map[string]any
	json.Unmarshal([]byte(usage), &u)
	if u["kind"] != "usage" || u["final"] != true || u["now"] == nil || u["partial"] != false {
		t.Errorf("usage envelope: %s", usage)
	}
	for _, name := range []string{"harness", "id", "folder", "first", "last", "models", "model_days"} {
		if _, ok := u["sessions"].([]any)[0].(map[string]any)[name]; !ok {
			t.Errorf("usage session lacks %q: %s", name, usage)
		}
	}

	// Many sessions: the oldest are left out, the newest stays, and partial says one with use today was left out.
	var many []entry
	for i := range 300 {
		many = append(many, sessionOn(now, strings.Repeat("x", 20)+string(rune('a'+i%26))+jsonNumber(float64(i)), float64(1000+i)))
	}
	line, _ := stateReport(many, "working", time.Minute, now)
	var big map[string]any
	json.Unmarshal([]byte(line), &big)
	kept := idsOf(big, "body", "account")
	if len(line) > reportLimit || len(kept) == 0 || len(kept) >= 300 {
		t.Fatalf("report %d bytes with %d of 300 sessions", len(line), len(kept))
	}
	if !strings.HasSuffix(kept[len(kept)-1], "299") || big["body"].(map[string]any)["account"].(map[string]any)["partial"] != true {
		t.Errorf("the newest session must stay and partial must say so: last %q", kept[len(kept)-1])
	}
}

// Claim 4: a harness that cannot be read keeps its rows and is read again from its earlier time; an unreadable Claude
// session keeps its message ids.
func TestHarnessThatCannotBeReadKeepsItsRowsAndItsEarlierTime(t *testing.T) {
	claude := session("c1", 5)
	claude["harness"] = json.RawMessage(`"claude"`)
	claude["claimed"] = json.RawMessage(`["m1","m2"]`)
	before := cache{ReadAt: 100, Sessions: map[string]entry{claude.key(): claude, session("p1", 6).key(): session("p1", 6)}, Held: map[string]float64{}}
	unreadable := entry{"harness": json.RawMessage(`"claude"`), "id": json.RawMessage(`"c1"`), "claimed": json.RawMessage("null")}
	after := merge(before, readResult{Present: map[string][]string{"claude": nil, "pi": {"p1"}}, Sessions: []entry{unreadable}}, 160)
	if len(after.Sessions) != 2 {
		t.Fatalf("rows lost: %v", after.Sessions)
	}
	if string(after.Sessions[claude.key()]["claimed"]) != `["m1","m2"]` {
		t.Errorf("the message ids were lost: %s", after.Sessions[claude.key()]["claimed"])
	}
	if after.ReadAt != 160 || after.Held["claude"] != 100 || len(after.Held) != 1 {
		t.Errorf("held %v read_at %v: claude must be read again from 100", after.Held, after.ReadAt)
	}
	in := inputOf(after)
	if in.since != 158 || in.held["claude"] != 98 || len(in.known["c1"]) != 2 {
		t.Errorf("next read %+v", in)
	}
	// Read once more and again unreadable: the earlier time stays.
	again := merge(after, readResult{Present: map[string][]string{"claude": nil}}, 220)
	if again.Held["claude"] != 100 {
		t.Errorf("held moved to %v", again.Held["claude"])
	}
}

// Claim 6: a failure or recovery is one line each, and holds neither the token nor the broker's words.
func TestFailureAndRecoveryAreOneLineEachWithNoTokenOrBrokerWords(t *testing.T) {
	b := newBroker(t)
	dir := t.TempDir()
	tokenFile := b.tokenFile(t, dir, "factory-c-3")
	r, lines := newReporter(b, tokenFile, filepath.Join(dir, "cache.json"), func(sessionsInput) (readResult, error) { return readResult{}, nil })
	cycle := func() { r.cycle(context.Background(), "working", false, 5*time.Second, 2*time.Second) }

	b.mu.Lock()
	b.answer = func(string) []byte { return []byte(`{"ok":false,"error":"BROKERWORDS SECRETSIGNATURE"}`) }
	b.mu.Unlock()
	cycle()
	cycle()
	if len(*lines) != 1 {
		t.Fatalf("lines after two failed cycles: %q", *lines)
	}
	b.mu.Lock()
	b.answer = func(string) []byte { return []byte(`{"ok":true}`) }
	b.mu.Unlock()
	cycle()
	cycle()
	if len(*lines) != 2 {
		t.Fatalf("lines after recovery: %q", *lines)
	}
	// A broker that is gone: one line again, still no leak (the file's address is the broker's).
	data, _ := json.Marshal(jobtoken.File{Token: "x", Broker: "nats://127.0.0.1:1"})
	os.WriteFile(tokenFile, data, 0o600)
	cycle()
	for _, line := range *lines {
		for _, leak := range []string{"SECRETSIGNATURE", "BROKERWORDS", "127.0.0.1", b.url} {
			if strings.Contains(line, leak) {
				t.Errorf("a line holds %q: %s", leak, line)
			}
		}
	}
	if len(*lines) != 3 {
		t.Errorf("lines: %q", *lines)
	}
}

// Claim 2, a read that hangs: the last pair is still sent, from the cache as it stands, within the exit limit.
func TestLastPairIsSentFromTheCacheWhenTheReadHangs(t *testing.T) {
	b := newBroker(t)
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	if err := writeCache(cachePath, cache{ReadAt: 1, Sessions: map[string]entry{session("old", 1).key(): session("old", 1)}, Held: map[string]float64{}}); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	defer close(release)
	r, _ := newReporter(b, b.tokenFile(t, dir, "factory-d-4"), cachePath, func(sessionsInput) (readResult, error) { <-release; return readResult{}, nil })
	start, done := time.Now(), make(chan struct{})
	go func() { r.last(); close(done) }()
	select {
	case <-done:
	case <-time.After(r.exitWithin + time.Second):
		t.Fatal("the last pair did not end in its limit")
	}
	if took := time.Since(start); took > r.exitWithin {
		t.Errorf("took %v, limit %v", took, r.exitWithin)
	}
	reports := b.reports("factory-d-4")
	if len(reports) != 2 || reports[0]["body"].(map[string]any)["state"] != "idle" || reports[1]["final"] != true {
		t.Fatalf("the last pair: %v", reports)
	}
	if got := idsOf(reports[1]); len(got) != 1 || got[0] != "old" {
		t.Errorf("the pair must hold the cache as it stands: %v", got)
	}
}

type tool struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	exit  chan error
	errs  *bytes.Buffer
}

func startTool(t *testing.T, args ...string) *tool {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &tool{cmd: exec.Command(exe, append([]string{"report"}, args...)...), exit: make(chan error, 1), errs: &bytes.Buffer{}}
	// A race build sleeps a second as it exits (atexit_sleep_ms), which is not the tool's own time.
	p.cmd.Env = append(os.Environ(), "MODEL_USE_TEST_AS_TOOL=1", "GORACE=atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	p.cmd.Stderr = p.errs
	if p.stdin, err = p.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { p.exit <- p.cmd.Wait() }()
	t.Cleanup(func() { p.cmd.Process.Kill() })
	return p
}

func waitFor(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Claim 2, a lock and a broker that hang: closing the input still ends the process within its limit, with the pair tried.
// A real process, as the launcher starts it.
func TestRealProcessExitsWithinItsLimitWhenTheLockAndTheBrokerHang(t *testing.T) {
	b := newBroker(t)
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	token := b.tokenFile(t, dir, "factory-e-5")
	p := startTool(t, "--token-file", token, "--cache", cachePath, "--home", t.TempDir(), "--every", "50ms", "--exit-within", "3s")
	waitFor(t, "the first reports", 20*time.Second, func() bool { return len(b.reports("factory-e-5")) >= 2 })

	held, err := os.OpenFile(cachePath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	ok, err := tryLock(held)
	if err != nil || !ok {
		t.Fatalf("test lock: %v %v", ok, err)
	}
	b.mu.Lock()
	b.answer = func(string) []byte { return nil } // takes the message and never answers
	b.mu.Unlock()
	p.stdin.Close()
	start := time.Now()
	select {
	case err := <-p.exit:
		if err != nil {
			t.Errorf("exit: %v\n%s", err, p.errs)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the process did not exit")
	}
	if took := time.Since(start); took > 3500*time.Millisecond {
		t.Errorf("exit took %v, limit 3s", took)
	}
	if strings.Contains(p.errs.String(), "SECRETSIGNATURE") {
		t.Errorf("stderr holds the token: %s", p.errs)
	}
}
