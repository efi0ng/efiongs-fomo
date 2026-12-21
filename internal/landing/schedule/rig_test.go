package schedule

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// memStore is a log store in memory. busy says the update's guard is held: no call may be made then.
type memStore struct {
	t          *testing.T
	objects    map[string]string
	puts       []string // the keys written, in order
	claimErr   error    // PutIfAbsent fails
	putErr     func(key string) error
	syncErr    error
	syncOnly   map[string]error // Sync fails for a prefix that ends with the key
	busy       *bool
	calls      int
	claimsMade int
}

func newStore(t *testing.T) *memStore { return &memStore{t: t, objects: map[string]string{}} }

func (m *memStore) call() {
	m.t.Helper()
	m.calls++
	if m.busy != nil && *m.busy {
		m.t.Errorf("a call to the log store was made while the update's guard was held")
	}
}

func (m *memStore) Sync(_ context.Context, prefix, folder, _ string) error {
	m.call()
	for suffix, err := range m.syncOnly {
		if strings.HasSuffix(prefix, suffix) {
			return err
		}
	}
	if m.syncErr != nil {
		return m.syncErr
	}
	for key, text := range m.objects {
		if rel, ok := strings.CutPrefix(key, prefix+"/"); ok && !strings.Contains(rel, "/") {
			if err := os.MkdirAll(folder, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(folder, rel), []byte(text), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *memStore) Put(_ context.Context, key, text string) error {
	m.call()
	if m.putErr != nil {
		if err := m.putErr(key); err != nil {
			return err
		}
	}
	m.objects[key] = text
	m.puts = append(m.puts, key)
	return nil
}

func (m *memStore) Get(_ context.Context, key string) (string, bool, error) {
	m.call()
	text, ok := m.objects[key]
	return text, ok, nil
}

func (m *memStore) PutIfAbsent(_ context.Context, key, text string) (bool, error) {
	m.call()
	if m.claimErr != nil {
		return false, m.claimErr
	}
	if _, ok := m.objects[key]; ok {
		return false, nil
	}
	m.objects[key] = text
	m.claimsMade++
	return true, nil
}

// records are the schedule's records, oldest first, as documents.
func (m *memStore) records(prefix, name string) []map[string]any {
	var keys []string
	for key := range m.objects {
		if strings.HasPrefix(key, path.Join(prefix, recordsFolder, name)+"/") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var docs []map[string]any
	for _, key := range keys {
		var d map[string]any
		if err := json.Unmarshal([]byte(m.objects[key]), &d); err != nil {
			m.t.Fatalf("%s: %v", key, err)
		}
		docs = append(docs, d)
	}
	return docs
}

func (m *memStore) results(prefix, name string) []string {
	var out []string
	for _, d := range m.records(prefix, name) {
		out = append(out, d["result"].(string))
	}
	return out
}

// fakeJobs is a job service that runs nothing: a test says when a job ends.
type fakeJobs struct {
	jobs        map[string]daemon.Job
	started     []string
	startErr    error
	startedArgs [][]string
	startPanic  bool
	getErr      error
	unavailable string
}

func newJobs() *fakeJobs { return &fakeJobs{jobs: map[string]daemon.Job{}} }

func (f *fakeJobs) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	if f.startPanic {
		panic("the start crashed")
	}
	if f.startErr != nil {
		return daemon.Job{}, f.startErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	f.started = append(f.started, id)
	f.startedArgs = append(f.startedArgs, args)
	f.jobs[id] = daemon.Job{ID: id, Kind: kind, State: "running"}
	return f.jobs[id], nil
}

func (f *fakeJobs) Get(_ context.Context, id string) (daemon.Job, error) {
	if f.getErr != nil {
		return daemon.Job{}, f.getErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return daemon.Job{}, daemon.Unknown{Reason: "the service has no record of " + id}
}

func (f *fakeJobs) Running(context.Context) ([]daemon.Job, error) { return nil, nil }

func (f *fakeJobs) end(id string, code int) {
	j := f.jobs[id]
	j.State, j.ExitCode = "ended", &code
	f.jobs[id] = j
}

// withReason is a service that says it cannot be used.
type withReason struct{ *fakeJobs }

func (w withReason) Unavailable() string { return w.fakeJobs.unavailable }

// guard is an update's guard: it counts how it is taken and given back, and says the store is busy while it is held.
type guard struct {
	holding     bool   // an update holds the projects
	takeHold    func() // run when the guard is asked for, before it answers: an update that begins at that moment
	taken, gave int
	busy        *bool
}

func (g *guard) hold() (func(), bool) {
	if g.takeHold != nil {
		g.takeHold()
	}
	if g.holding {
		return nil, true
	}
	g.taken++
	*g.busy = true
	return func() { g.gave++; *g.busy = false }, false
}

type rig struct {
	t     *testing.T
	store *memStore
	jobs  *fakeJobs
	guard *guard
	dir   string
	now   time.Time
	said  []string
	s     *Scheduler
}

var day1 = time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)

func newRig(t *testing.T, sweeps ...daemon.Schedule) *rig {
	t.Helper()
	r := &rig{t: t, store: newStore(t), jobs: newJobs(), dir: t.TempDir(), now: day1}
	busy := false
	r.store.busy = &busy
	r.guard = &guard{busy: &busy}
	r.restart(sweeps...)
	return r
}

// restart is a new daemon over the same records.
func (r *rig) restart(sweeps ...daemon.Schedule) {
	if len(sweeps) == 0 {
		sweeps = r.s.Sweeps
	}
	r.s = New(sweeps, ".", filepath.Join(r.dir, "records"), r.store, r.jobs)
	r.s.Now = func() time.Time { return r.now }
	r.s.Say = func(line string) { r.said = append(r.said, line) }
	r.s.Hold = r.guard.hold
	os.RemoveAll(filepath.Join(r.dir, "records"))
}

func (r *rig) tick() string {
	r.t.Helper()
	line, err := r.s.Tick(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return line
}

func (r *rig) day(n int) { r.now = day1.AddDate(0, 0, n-1) }

var errNoStore = errors.New("the log store did not answer")

func sw(name string, days int) daemon.Schedule {
	return daemon.Schedule{Name: name, Kind: name + "-run", Days: days}
}
