package landing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const (
	deploySecret = "DEPLOY-KEY-SECRET-BYTES"
	tokenSecret  = "JOB-TOKEN-SECRET-VALUE"
	leaseSecret  = "the-lease-marker"
)

// TestMain makes the test binary the lease's command: with LANDING_TEST_CHILD set it is `landing pod`, as the lease runs it on
// the pod it holds, instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("LANDING_TEST_CHILD") != "" {
		pollEvery, lostAfter = 10*time.Millisecond, 2
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		os.Exit(PodMain(ctx, os.Args[2:], os.Getenv, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// fakePod is a pod's SSH as the pod steps use it: it answers the commands they send from a script and keeps the rest.
type fakePod struct {
	t       *testing.T
	srv     *sshtest.Server
	pod     podssh.Pod
	keyFile string // the pod login's private key, as the lease gives its path

	mu             sync.Mutex
	polls          int
	script         []string             // the lines the start script prints
	exitAfter      int                  // the poll from which the script has finished (0: never)
	exitCode       string               // the exit status it ends with
	out            map[string]string    // the pod's output folder: name -> text
	jobFiles       map[string][2]string // the job folder: name -> {"f" or "l", text}
	catFails       map[string]bool      // a file whose copy breaks off
	outLinks       map[string]bool      // the names in the output folder that are links
	loseAfterStart bool                 // the pod goes away once it has started the script
}

const readingText = `{"free": 16, "slowdown": 1.1}`

func newFakePod(t *testing.T) *fakePod {
	t.Helper()
	private, public := sshtest.NewKey(t)
	p := &fakePod{t: t, srv: sshtest.Start(t, public), exitAfter: 1, exitCode: "18", out: map[string]string{}, jobFiles: map[string][2]string{}, catFails: map[string]bool{}}
	p.srv.Reply = p.reply
	client, err := podssh.NewClient(private)
	if err != nil {
		t.Fatal(err)
	}
	client.Timeout = 5 * time.Second
	p.pod = podssh.Pod{Client: client, Target: podssh.Target{Address: p.srv.Address, Port: p.srv.Port, User: "runner"}, HostKey: p.srv.HostKey}
	p.keyFile = filepath.Join(t.TempDir(), "pod-key")
	if err := os.WriteFile(p.keyFile, private, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *fakePod) access() pool.PodAccess {
	return pool.PodAccess{Name: "pod-1", Provider: "prov", Address: p.srv.Address, Port: p.srv.Port, User: "runner", HostKey: p.srv.HostKey}
}

func (p *fakePod) pollCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.polls
}

func (p *fakePod) reply(cmd string) (string, uint32, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case cmd == pinnedReading: // the pod has curl and sha256sum, and no pod-check until this puts it there
		return readingText + "\n", 0, true
	case strings.Contains(cmd, "pod-check reading"):
		return "sh: 1: pod-check: not found\n", 127, true
	case strings.HasPrefix(cmd, "mkdir -p /work/out;"): // the start of the script
		if p.loseAfterStart {
			defer p.srv.Close()
		}
		return "started\n", 0, true
	case strings.HasPrefix(cmd, "code=$(cat"):
		p.polls++
		var seen int
		fmt.Sscanf(cmd[strings.Index(cmd, "tail -n +")+len("tail -n +"):], "%d", &seen)
		var b strings.Builder
		for _, line := range p.script[min(seen-1, len(p.script)):] {
			b.WriteString(line + "\n")
		}
		b.WriteString("\n@@EXIT:")
		if p.exitAfter > 0 && p.polls >= p.exitAfter {
			b.WriteString(p.exitCode)
		}
		return b.String() + "\n", 0, true
	case strings.HasPrefix(cmd, "find -P /work/out "):
		var names []string
		for name := range p.out {
			if !p.outLinks[name] || !strings.Contains(cmd, "-type f") {
				names = append(names, name)
			}
		}
		return strings.Join(names, "\n") + "\n", 0, true
	case strings.Contains(cmd, "find -P"):
		var b strings.Builder
		for name, f := range p.jobFiles {
			b.WriteString(f[0] + "\t" + name + "\n")
		}
		return b.String(), 0, true
	case strings.HasPrefix(cmd, "cat '"):
		path := strings.Trim(strings.TrimPrefix(cmd, "cat "), "'")
		if strings.HasPrefix(path, "/work/out/") {
			name := strings.TrimPrefix(path, "/work/out/")
			if p.catFails[name] {
				return p.out[name][:3], 1, true
			}
			return p.out[name], 0, true
		}
		if f, ok := p.jobFiles[strings.TrimPrefix(path, jobDir+"/")]; ok {
			return f[1], 0, true
		}
	}
	return "", 0, false
}

// uploads is what clients sent as the input of an upload, by the path it was written to.
func (p *fakePod) uploads() map[string]string {
	got := map[string]string{}
	for _, c := range p.srv.Commands() {
		if i := strings.LastIndex(c.Line, "cat > "); i >= 0 {
			got[strings.Trim(c.Line[i+len("cat > "):], "'")] = c.Stdin
		}
	}
	return got
}

// fakeStore is ci-logs in memory.
type fakeStore struct {
	mu       sync.Mutex
	tokenErr error
	putErr   error
	events   map[string]string // key -> the sha of its written event
	objects  map[string]string // key -> text, as stored (anyone with the bucket key may have put it)
	calls    []string
	put      map[string]string // PutDir: name -> text of the last folder stored
	putAt    string
}

func newFakeStore() *fakeStore {
	return &fakeStore{events: map[string]string{}, objects: map[string]string{}}
}

func (s *fakeStore) note(format string, a ...any) {
	s.mu.Lock()
	s.calls = append(s.calls, fmt.Sprintf(format, a...))
	s.mu.Unlock()
}

func (s *fakeStore) Token(_ context.Context, kind, job, out string) error {
	s.note("token %s %s", kind, job)
	if s.tokenErr != nil {
		return s.tokenErr
	}
	return os.WriteFile(out, []byte(tokenSecret), 0o600)
}

func (s *fakeStore) Written(_ context.Context, key string, seconds int) (string, error) {
	s.note("written %s %d", key, seconds)
	return s.events[key], nil
}

func (s *fakeStore) Fetch(_ context.Context, key, out, want string) error {
	s.note("fetch %s", key)
	text, ok := s.objects[key]
	if !ok || hashOf(text) != want {
		return fmt.Errorf("the object's hash is not %s", want[:8])
	}
	return os.WriteFile(out, []byte(text), 0o644)
}

func (s *fakeStore) List(_ context.Context, prefix string) ([]Object, error) {
	var found []Object
	for key, text := range s.objects {
		if strings.HasPrefix(key, prefix) {
			found = append(found, Object{Key: key, Size: len(text)})
		}
	}
	return found, nil
}

func (s *fakeStore) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := s.objects[key]
	return text, ok, nil
}

func (s *fakeStore) PutDir(_ context.Context, prefix, folder string) error {
	s.note("put-dir %s", prefix)
	if s.putErr != nil {
		return s.putErr
	}
	s.put, s.putAt = map[string]string{}, prefix
	return filepath.WalkDir(folder, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			rel, _ := filepath.Rel(folder, path)
			s.put[filepath.ToSlash(rel)] = string(data)
		}
		return err
	})
}

// stepsRig is what RunPod is run with.
type stepsRig struct {
	t      *testing.T
	pod    *fakePod
	store  *fakeStore
	spec   Spec
	said   []string
	stages []string
}

func newSteps(t *testing.T) *stepsRig {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"deploy": deploySecret, "start.sh": "echo start\n", "cistore-linux": "ELF"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &stepsRig{t: t, pod: newFakePod(t), store: newFakeStore()}
	s.spec = Spec{RunID: "20261218-100000-plan-abcdef0", LogKind: "runs", DeployKey: filepath.Join(dir, "deploy"), StartScript: filepath.Join(dir, "start.sh"),
		StartName: "start.sh", Environment: map[string]string{"BRANCH": "b"}, ReadingCommand: pinnedReading, Out: filepath.Join(dir, "out"),
		Cistore: CistoreSpec{Pod: filepath.Join(dir, "cistore-linux")}}
	return s
}

func (s *stepsRig) run(ctx context.Context) error {
	s.t.Helper()
	pollEvery, lostAfter = time.Millisecond, 3
	d := PodDeps{Store: s.store, Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		Stage: func(stage string, percent int, _ bool) {
			s.stages = append(s.stages, fmt.Sprintf("%s|%d", stage, percent))
		},
		Say: func(line string) { s.said = append(s.said, line) }}
	return d.RunPod(ctx, s.spec, s.pod.pod, "prov", "Card A")
}

func (s *stepsRig) outcome() Outcome {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.spec.Out, OutcomeName))
	if err != nil {
		s.t.Fatal(err)
	}
	var o Outcome
	if err := json.Unmarshal(data, &o); err != nil {
		s.t.Fatal(err)
	}
	return o
}

// vclock moves only when a caller waits on it: a wait ends at once and the time has passed.
type vclock struct {
	mu  sync.Mutex
	off time.Duration
}

func (c *vclock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.off)
}

func (c *vclock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	c.off += d
	c.mu.Unlock()
	ch := make(chan time.Time, 1)
	ch <- c.Now()
	return ch
}

// fakePool grants the pods of its script and answers every other request "no pod"; it records every call.
type fakePool struct {
	clock     *vclock
	mu        sync.Mutex
	script    []pool.Reply
	requests  []pool.RequestIn
	releases  []pool.LeaseIn
	onRelease func()
	refuse    error // what a release is answered with
}

func (p *fakePool) Request(_ context.Context, in pool.RequestIn) (pool.Reply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, in)
	if len(p.script) == 0 {
		return pool.Reply{V: 1, NoPod: true, Error: "no pod within 60 s"}, nil
	}
	reply := p.script[0]
	p.script = p.script[1:]
	reply.RunningSince = p.clock.Now()
	return reply, nil
}

func (p *fakePool) Renew(context.Context, pool.LeaseIn) (pool.Reply, error) {
	return pool.Reply{V: 1, OK: true}, nil
}

func (p *fakePool) Release(_ context.Context, in pool.LeaseIn) (pool.Reply, error) {
	p.mu.Lock()
	p.releases = append(p.releases, in)
	hook := p.onRelease
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	if p.refuse != nil {
		return pool.Reply{}, p.refuse
	}
	return pool.Reply{V: 1, OK: true, State: "released", Cost: &pool.Cost{Total: 0.25}}, nil
}

func (p *fakePool) asked() []pool.RequestIn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pool.RequestIn(nil), p.requests...)
}

func (p *fakePool) released() []pool.LeaseIn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pool.LeaseIn(nil), p.releases...)
}

func (p *fakePod) grant() pool.Reply {
	a := p.access()
	return pool.Reply{V: 1, OK: true, Lease: leaseSecret, Card: "Card A", PricePerH: 1.5, Pod: &a}
}

// rentRig is a run on a leased pod: a fake pool, a pod, and the real child command.
type rentRig struct {
	*stepsRig
	env     Env
	pool    *fakePool
	rental  Rental
	prep    Prepared
	landing string // the daemon's landing.json
	lines   []string
	mu      sync.Mutex
}

func newRent(t *testing.T) *rentRig {
	t.Helper()
	needSh(t)
	t.Setenv("LANDING_TEST_CHILD", "1")
	s := newSteps(t)
	dir := t.TempDir()
	clock := &vclock{}
	r := &rentRig{stepsRig: s, pool: &fakePool{clock: clock}, landing: filepath.Join(dir, "landing.json")}
	r.pool.script = []pool.Reply{s.pod.grant()}
	os.WriteFile(r.landing, []byte(`{"pr": 42, "head": "0123456789abcdef", "started": "2026-12-04T10:00:00+00:00"}`), 0o644)
	limits := Limits{Scope: 20, Git: 20, Clone: 20, Command: 20, Ready: 300, Renting: 900, PodCap: 1652, Renew: 1, Poll: 1, Grace: 1, FailedMax: 2, Removed: 2, MinFreeCPUs: 8, MaxSlowdown: 2}
	r.env = Env{Settings: Settings{StartScript: "ci/start.sh", BotName: "The Bot", BotEmail: "bot@example.invalid", Cards: []string{"Card A"}, Limits: limits},
		Release: pinRelease(t), Dir: dir, Git: func(context.Context, string, ...string) (int, string) { return 0, "https://example.invalid/o/r.git" },
		Say: func(line string) { r.mu.Lock(); r.lines = append(r.lines, line); r.mu.Unlock() }}
	store := filepath.Join(dir, "cistore")
	os.WriteFile(store, []byte(`#!/bin/sh
cmd=$1; shift
case $cmd in
  token) while [ $# -gt 0 ]; do [ "$1" = --out ] && out=$2; shift; done; [ -f "$FAKE_NO_TOKEN" ] && exit 1; printf '%s' '`+tokenSecret+`' > "$out" ;;
  wait) echo "event `+hashOf("x")+`" ;;
esac
`), 0o755)
	r.rental = Rental{Deps: lease.Deps{Pool: r.pool, Clock: clock, Reader: func(context.Context, pool.PodAccess) (lease.Reading, error) {
		return lease.Reading{Free: 16, Slowdown: 1}, nil
	}},
		KeyFile: s.pod.keyFile, Command: []string{os.Args[0], "pod"}, RunID: s.spec.RunID, By: "daemon",
		// as on a product box: the job publishes each stage, and the daemon writes it into its record
		Stage:   NewStages(time.Now, func(s StageState) bool { return WriteStage(r.landing, s) }),
		Cistore: CistoreSpec{Program: store, Config: "cfg", Pod: s.spec.Cistore.Pod}}
	r.prep = Prepared{Request: Request{Job: "job-1", Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40), Branch: "wip/x", PR: 42, Plan: "plan-x", Target: "main"},
		Work: dir, Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40), StartScript: "echo start\n", Scope: Scope{Key: Full, Static: true}, Cap: 0.67, Key: []byte(deploySecret)}
	return r
}

func (r *rentRig) said() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.lines, "\n")
}

func (r *rentRig) rent(ctx context.Context) (Leased, error) {
	l, err := r.env.Rent(ctx, r.prep, r.rental)
	if l.Close != nil {
		r.t.Cleanup(l.Close)
	}
	return l, err
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
