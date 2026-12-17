package lease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// secretLease is the lease id of every grant: no output and no report may show it.
const secretLease = "the-lease-marker"

// TestMain makes the test binary the child COMMAND and the project's check: with LEASE_TEST_CHILD set it does what
// its first argument says and exits, instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("LEASE_TEST_CHILD") != "" {
		os.Exit(child(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func child(args []string) int {
	switch args[0] {
	case "env": // write the pod's variables to a file, then run a while
		var b strings.Builder
		for _, e := range os.Environ() {
			if strings.HasPrefix(e, "POD_") {
				b.WriteString(e + "\n")
			}
		}
		b.WriteString("KEYFILE_CONTENT=")
		if data, err := os.ReadFile(os.Getenv("POD_KEY_FILE")); err == nil {
			b.Write(data)
		}
		if err := os.WriteFile(args[1], []byte(b.String()), 0o600); err != nil {
			return 9
		}
		time.Sleep(150 * time.Millisecond)
	case "exit":
		return int(args[1][0] - '0')
	case "sleep":
		time.Sleep(30 * time.Second)
	case "ignore": // ignores the interrupt, as a command may
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		time.Sleep(30 * time.Second)
	case "refuse-pod": // the project's check: refuses the pod named in args[1]
		if os.Getenv("POD_NAME") == args[1] {
			return 1
		}
	}
	return 0
}

// vclock is a clock that moves only when a caller waits on it: a wait ends at once and the time has passed.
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

// fakePool answers each request from its script, then with an early "no pod"; it records every call.
type fakePool struct {
	clock  *vclock
	mu     sync.Mutex
	script []pool.Reply
	// RenewReply, when set, answers every renewal.
	renewReply *pool.Reply
	requests   []pool.RequestIn
	renews     int
	releases   []pool.LeaseIn
	releasedAt []time.Time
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
	if reply.OK {
		reply.RunningSince = p.clock.Now()
	}
	return reply, nil
}

func (p *fakePool) Renew(context.Context, pool.LeaseIn) (pool.Reply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.renews++
	if p.renewReply != nil {
		return *p.renewReply, nil
	}
	return pool.Reply{V: 1, OK: true}, nil
}

func (p *fakePool) Release(_ context.Context, in pool.LeaseIn) (pool.Reply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.releases = append(p.releases, in)
	p.releasedAt = append(p.releasedAt, time.Now())
	return pool.Reply{V: 1, OK: true, State: "released", Cost: &pool.Cost{Total: 0.25}}, nil
}

func (p *fakePool) snapshot() (requests []pool.RequestIn, releases []pool.LeaseIn, renews int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pool.RequestIn(nil), p.requests...), append([]pool.LeaseIn(nil), p.releases...), p.renews
}

// grant is a granted landing pod of a provider.
func grant(name, provider string) pool.Reply {
	return pool.Reply{V: 1, OK: true, Lease: secretLease, Card: "card-" + name, PricePerH: 1.5,
		Pod: &pool.PodAccess{Name: name, Provider: provider, Address: "10.0.0.7", Port: 2222, User: "runner", HostKey: "ssh-ed25519 AAAA"}}
}

// gaveUp is a rental the pool gave up, naming its provider.
func gaveUp(provider string) pool.Reply {
	return pool.Reply{V: 1, NoPod: true, Provider: provider, Error: "no provider could rent a pod"}
}

// noStock is a rental the pool could not make for want of a card on offer: it names no provider.
func noStock() pool.Reply {
	return pool.Reply{V: 1, NoPod: true, Error: "no allowed card is on offer at or under the price cap"}
}

var fitHost = Reading{Free: 16, Slowdown: 1.1}

type rig struct {
	t        *testing.T
	pool     *fakePool
	clock    *vclock
	progress *bytes.Buffer
	reader   Reader
	settings Settings
}

func newRig(t *testing.T, script ...pool.Reply) *rig {
	t.Helper()
	t.Setenv("LEASE_TEST_CHILD", "1")
	clock := &vclock{}
	return &rig{t: t, clock: clock, pool: &fakePool{clock: clock, script: script}, progress: &bytes.Buffer{},
		reader: func(context.Context, pool.PodAccess) (Reading, error) { return fitHost, nil },
		settings: Settings{Plan: "p", Branch: "b", For: "PR-1", By: "daemon", KeyFile: "/keys/id",
			Ready: 5 * time.Minute, Renting: 15 * time.Minute, MaxFailedStarts: 5, RemovedBeforeUse: 2, Cap: time.Hour,
			Renew: 10 * time.Millisecond, Poll: 5 * time.Millisecond, Grace: time.Second, MinFreeCPUs: 8, MaxSlowdown: 2,
			Command: []string{os.Args[0], "exit", "0"}}}
}

func (g *rig) run(ctx context.Context) Report {
	g.t.Helper()
	return Run(ctx, Deps{Pool: g.pool, Clock: g.clock, Reader: g.reader, Progress: g.progress}, g.settings)
}

// events are the progress lines, decoded.
func (g *rig) events() []event {
	var out []event
	for _, line := range strings.Split(strings.TrimSpace(g.progress.String()), "\n") {
		var e event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			g.t.Fatalf("progress line %q: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

func assertNoLease(t *testing.T, what string, text []byte) {
	t.Helper()
	if bytes.Contains(text, []byte(secretLease)) {
		t.Errorf("%s shows the lease id", what)
	}
}

var errUnreachable = errors.New("connection refused")
