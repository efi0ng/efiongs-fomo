package suite

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// limited fails the test when a call has no 30-second limit: every call of a pass to git, the log store and the tracker has one.
func limited(t *testing.T, ctx context.Context, what string) {
	t.Helper()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > daemon.CallLimit+time.Second {
		t.Errorf("%s was called without the %s limit", what, daemon.CallLimit)
	}
}

// memStore is a log store in memory, keys as the project's place gives them.
type memStore struct {
	t        *testing.T
	mu       sync.Mutex
	objects  map[string]string
	putErr   func(key string) error
	claimErr error
	creates  []string // the keys written by PutIfAbsent
}

func newStore(t *testing.T) *memStore { return &memStore{t: t, objects: map[string]string{}} }

func wanted(globs, rel string) bool {
	for _, g := range strings.Split(globs, ",") {
		for _, name := range []string{rel, path.Base(rel)} {
			if ok, _ := path.Match(g, name); ok {
				return true
			}
		}
	}
	return globs == ""
}

func (m *memStore) Sync(ctx context.Context, prefix, folder, only string) error {
	limited(m.t, ctx, "a sync of the log store")
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, text := range m.objects {
		rel, ok := strings.CutPrefix(key, prefix+"/")
		if !ok || !wanted(only, rel) {
			continue
		}
		file := filepath.Join(folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (m *memStore) Put(ctx context.Context, key, text string) error {
	limited(m.t, ctx, "a put to the log store")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		if err := m.putErr(key); err != nil {
			return err
		}
	}
	m.objects[key] = text
	return nil
}

func (m *memStore) PutIfAbsent(ctx context.Context, key, text string) (bool, error) {
	limited(m.t, ctx, "a claim in the log store")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.claimErr != nil {
		return false, m.claimErr
	}
	if _, ok := m.objects[key]; ok {
		return false, nil
	}
	m.objects[key] = text
	m.creates = append(m.creates, key)
	return true, nil
}

func (m *memStore) Get(ctx context.Context, key string) (string, bool, error) {
	limited(m.t, ctx, "a read of the log store")
	m.mu.Lock()
	defer m.mu.Unlock()
	text, ok := m.objects[key]
	return text, ok, nil
}

func (m *memStore) has(key string) bool { _, ok := m.objects[key]; return ok }

// with is the keys under a folder.
func (m *memStore) with(prefix string) []string {
	var keys []string
	for k := range m.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// fakeJobs is a job service that runs nothing: a test says when a job ends.
type fakeJobs struct {
	now     func() time.Time
	jobs    map[string]daemon.Job
	started []string
}

func (f *fakeJobs) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	f.started = append(f.started, id)
	f.jobs[id] = daemon.Job{ID: id, Kind: kind, State: "running", Started: f.now()}
	return f.jobs[id], nil
}

func (f *fakeJobs) Get(_ context.Context, id string) (daemon.Job, error) {
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return daemon.Job{}, daemon.Unknown{Reason: "no record of " + id}
}

func (f *fakeJobs) Running(context.Context) ([]daemon.Job, error) { return nil, nil }

func (f *fakeJobs) end(id string, code int) {
	j := f.jobs[id]
	j.State, j.ExitCode = "ended", &code
	f.jobs[id] = j
}

// fakeSource is the project's git: the target's head, a known-flaky list and the landings.
type fakeSource struct {
	t         *testing.T
	head      string
	headErr   error
	flaky     []quality.Flaky
	flakyErr  error
	flakyRef  string
	merges    []Merge
	mergeErr  error
	headCalls int
}

func (s *fakeSource) Head(ctx context.Context) (string, error) {
	limited(s.t, ctx, "the fetch of the target's head")
	s.headCalls++
	return s.head, s.headErr
}

func (s *fakeSource) KnownFlaky(ctx context.Context, ref string) ([]quality.Flaky, error) {
	limited(s.t, ctx, "the read of the known-flaky list")
	s.flakyRef = ref
	return s.flaky, s.flakyErr
}

func (s *fakeSource) Merges(ctx context.Context, _, _ string) ([]Merge, error) {
	limited(s.t, ctx, "the read of the landings")
	return s.merges, s.mergeErr
}

// fakeTracker is a stand-in Linear: it keeps its issues and says what was asked of it.
type fakeTracker struct {
	t         *testing.T
	issues    []Issue
	down      error // every call fails
	relateErr error
	created   []string // titles
	comments  []string // identifier: text
	related   []string
	failNext  int // the next calls to Open that fail
}

func (f *fakeTracker) Open(ctx context.Context) ([]Issue, error) {
	limited(f.t, ctx, "the read of the open issues")
	if f.failNext > 0 {
		f.failNext--
		return nil, errors.New("Linear did not answer")
	}
	return slices.Clone(f.issues), f.down
}

func (f *fakeTracker) Create(ctx context.Context, title, text string) (string, error) {
	limited(f.t, ctx, "the filing of an issue")
	if f.down != nil {
		return "", f.down
	}
	id := "ACME-" + string(rune('1'+len(f.issues)))
	f.issues = append(f.issues, Issue{Identifier: id, Title: title, Text: title + "\n" + text})
	f.created = append(f.created, title)
	return id, nil
}

func (f *fakeTracker) Comment(ctx context.Context, identifier, text string) error {
	limited(f.t, ctx, "a comment")
	if f.down != nil {
		return f.down
	}
	for i := range f.issues {
		if f.issues[i].Identifier == identifier {
			f.issues[i].Text += "\n" + text
		}
	}
	f.comments = append(f.comments, identifier+": "+text)
	return nil
}

func (f *fakeTracker) Relate(ctx context.Context, identifier, other string) error {
	limited(f.t, ctx, "a relation")
	if f.relateErr != nil {
		return f.relateErr
	}
	f.related = append(f.related, identifier+" "+other)
	return nil
}

// rig is one daemon over the records of a project: made again by restart.
type rig struct {
	t        *testing.T
	store    *memStore
	jobs     *fakeJobs
	source   *fakeSource
	tracker  *fakeTracker
	dir      string
	now      time.Time
	said     []string
	lostSave bool // the job's own save of its record failed
	sched    *schedule.Scheduler
	task     *Task
}

var day1 = time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)

const head1, head2 = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, store: newStore(t), dir: t.TempDir(), now: day1}
	r.jobs = &fakeJobs{now: func() time.Time { return r.now }, jobs: map[string]daemon.Job{}}
	r.source = &fakeSource{t: t, head: head1}
	r.tracker = &fakeTracker{t: t}
	r.restart()
	return r
}

// restart is a new daemon over the same records, job service and tracker.
func (r *rig) restart() {
	records := filepath.Join(r.dir, "records")
	os.RemoveAll(records)
	r.task = New(r.store, r.source, r.tracker, ".", records, filepath.Join(r.dir, "full-suite"))
	r.task.Hour, r.task.Team, r.task.Target, r.task.Now = 3, "ACME", "main", func() time.Time { return r.now }
	r.task.Say = func(line string) { r.said = append(r.said, line) }
	r.sched = schedule.New([]daemon.Schedule{{Name: "suite", Kind: "suite-run", Days: 1, Task: daemon.TaskSuite}}, ".", records, r.store, r.jobs)
	r.sched.Tasks = map[string]schedule.Task{"suite": r.task}
	r.sched.Now = func() time.Time { return r.now }
	r.sched.Say = func(line string) { r.said = append(r.said, line) }
}

func (r *rig) tick() string {
	r.t.Helper()
	line, err := r.sched.Tick(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return line
}

func (r *rig) at(day, hour int) { r.now = time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

// doc is a run's job record: a verdict of the scheduler's own, readable, tested at head1.
func doc(runID, outcome string) landing.Document {
	d := landing.NewDocument("scheduled", "main", "main", true, true, true, "2026-12-19T03:00:05Z")
	d.RunID, d.BranchHead, d.Commit, d.ResultRead = &runID, ptr(head1), ptr(head1), ptr(true)
	d.Finish(outcome, "")
	if outcome == "suite_red" {
		d.RerunRC, d.FailedTests, d.RerunFailed = ptr(1), []string{"t/a.t::one"}, []string{"t/a.t::one"}
	}
	return d
}

func ptr[T any](v T) *T { return &v }

// leave writes the job's answer as `landing suite` does, after the service started the job, and ends the job.
func (r *rig) leave(d landing.Document) {
	r.t.Helper()
	r.answer(map[string]any{"started": r.now.Add(time.Second).Format("2006-01-02T15:04:05.000000-07:00"), "head": deref(d.BranchHead), "code": 0, "result": d})
	r.jobs.end(r.jobs.started[len(r.jobs.started)-1], 0)
}

func (r *rig) answer(m map[string]any) {
	r.t.Helper()
	data, _ := json.MarshalIndent(m, "", "  ")
	if err := os.MkdirAll(filepath.Join(r.dir, "full-suite"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "full-suite", "job.json"), data, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// record puts a run's job record on the log store, as the job's own save does.
func (r *rig) record(d landing.Document) {
	r.store.objects["scheduled/"+*d.RunID+"/job.json"] = string(d.Indented())
}

// run is a whole attempt: the pass that starts the job, the job's answer, the pass that settles it.
func (r *rig) run(d landing.Document) string {
	r.t.Helper()
	if r.tick(); len(r.jobs.started) == 0 {
		r.t.Fatalf("no job was started; said %v", r.said)
	}
	if !r.lostSave {
		r.record(d)
	}
	r.leave(d)
	return r.tick()
}

func (r *rig) sweepResults() []string {
	var out []string
	for _, key := range r.store.with("sweeps/suite/") {
		var rec map[string]any
		_ = json.Unmarshal([]byte(r.store.objects[key]), &rec)
		out = append(out, rec["result"].(string))
	}
	return out
}

func (r *rig) filingOf(runID string) map[string]any {
	var f map[string]any
	if text, ok := r.store.objects["scheduled/"+runID+"/filing.json"]; ok {
		_ = json.Unmarshal([]byte(text), &f)
	}
	return f
}
