package audit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// memStore is the log store in memory.
type memStore struct {
	objects map[string]string
	failPut bool // the store is out: Put fails
}

func (m *memStore) Sync(_ context.Context, prefix, folder, _ string) error {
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
	if m.failPut {
		return errors.New("log store unavailable")
	}
	m.objects[key] = text
	return nil
}
func (m *memStore) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := m.objects[key]
	return text, ok, nil
}
func (m *memStore) PutIfAbsent(_ context.Context, key, text string) (bool, error) {
	if _, ok := m.objects[key]; ok {
		return false, nil
	}
	m.objects[key] = text
	return true, nil
}

// records are the audit's records, oldest first.
func (m *memStore) records() []map[string]any {
	var keys []string
	for key := range m.objects {
		if strings.HasPrefix(key, "sweeps/audit/") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var docs []map[string]any
	for _, key := range keys {
		var d map[string]any
		if err := json.Unmarshal([]byte(m.objects[key]), &d); err != nil {
			panic(err)
		}
		docs = append(docs, d)
	}
	return docs
}

func (m *memStore) results() []string {
	var out []string
	for _, d := range m.records() {
		out = append(out, d["result"].(string))
	}
	return out
}

// fakeJobs is a job service that runs nothing: a test says when a job ends.
type fakeJobs struct {
	now  func() time.Time
	jobs map[string]daemon.Job
	args [][]string
	ids  []string // the ids of the jobs started, in order
	err  error    // Start fails with it
}

func (f *fakeJobs) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	if f.err != nil {
		return daemon.Job{}, f.err
	}
	f.args, f.ids = append(f.args, args), append(f.ids, id)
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

// fakeTracker is the team's issues: those open, and each filing.
type fakeTracker struct {
	open    []suite.Issue
	created []suite.Issue
	opens   int
}

func (f *fakeTracker) Open(context.Context) ([]suite.Issue, error) {
	f.opens++
	return slices.Clone(f.open), nil
}

func (f *fakeTracker) Create(_ context.Context, title, text string) (string, error) {
	i := suite.Issue{Identifier: "FOMO-" + string(rune('A'+len(f.created))), Title: title, Text: text}
	f.created = append(f.created, i)
	f.open = append(f.open, i)
	return i.Identifier, nil
}

func (f *fakeTracker) Comment(context.Context, string, string) error { return nil }
func (f *fakeTracker) Relate(context.Context, string, string) error  { return nil }

func (f *fakeTracker) close(id string) {
	f.open = slices.DeleteFunc(f.open, func(i suite.Issue) bool { return i.Identifier == id })
}

func (f *fakeTracker) titles() []string {
	var out []string
	for _, i := range f.created {
		out = append(out, i.Title)
	}
	return out
}

// fakeForge is the open audit pull requests; a closed one is gone.
type fakeForge struct {
	pulls     []Pull
	closed    []string // "#number: comment"
	reads     int
	down      error  // Pulls fails with it
	closeErr  error  // Close fails with it
	afterRead func() // runs once, after the next read: what happens on GitHub between two reads
}

func (f *fakeForge) Pulls(context.Context) ([]Pull, error) {
	f.reads++
	if f.down != nil {
		return nil, f.down
	}
	read := slices.Clone(f.pulls)
	if f.afterRead != nil {
		f.afterRead()
		f.afterRead = nil
	}
	return read, nil
}

func (f *fakeForge) Close(_ context.Context, p Pull, comment string) error {
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, "#"+itoa(p.Number)+" "+p.Branch+": "+comment)
	f.pulls = slices.DeleteFunc(f.pulls, func(q Pull) bool { return q.Number == p.Number })
	return nil
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// fakeCards chooses the first of its cards that is not skipped.
type fakeCards struct {
	cards []string
	asked [][]string
}

func (f *fakeCards) Next(_ context.Context, skip []string) (string, bool, error) {
	f.asked = append(f.asked, skip)
	for _, c := range f.cards {
		if !slices.Contains(skip, c) {
			return c, true, nil
		}
	}
	return "", false, nil
}

type rig struct {
	t       *testing.T
	store   *memStore
	jobs    *fakeJobs
	tracker *fakeTracker
	forge   *fakeForge
	cards   *fakeCards
	days    int // the schedule's period; 1 when not set
	dir     string
	now     time.Time
	said    []string
	task    *Task
	s       *schedule.Scheduler
}

var day1 = time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, store: &memStore{objects: map[string]string{}}, tracker: &fakeTracker{}, forge: &fakeForge{}, dir: t.TempDir(), now: day1,
		cards: &fakeCards{cards: []string{"a.md", "b.md"}}}
	r.jobs = &fakeJobs{now: func() time.Time { return r.now }, jobs: map[string]daemon.Job{}}
	r.restart()
	return r
}

// restart is a new daemon over the same records.
func (r *rig) restart() {
	os.RemoveAll(filepath.Join(r.dir, "records"))
	records, days := filepath.Join(r.dir, "records"), max(r.days, 1)
	r.task = New("audit", days, r.store, ".", records, filepath.Join(r.dir, "answer"), r.forge, r.cards, r.tracker)
	r.task.NoOKDays = 30
	r.task.Say = func(line string) { r.said = append(r.said, line) }
	r.s = schedule.New([]daemon.Schedule{{Name: "audit", Kind: "audit-run", Days: days, Task: daemon.TaskAudit}}, ".", records, r.store, r.jobs)
	r.s.Tasks = map[string]schedule.Task{"audit": r.task}
	r.s.Now = func() time.Time { return r.now }
	r.s.Say = func(line string) { r.said = append(r.said, line) }
}

func (r *rig) tick() string {
	r.t.Helper()
	line, err := r.s.Tick(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return line
}

// at is the n-th day of the test at the hour and minute.
func (r *rig) at(n, hour, minute int) {
	r.now = day1.AddDate(0, 0, n-1).Add(time.Duration(hour-3)*time.Hour + time.Duration(minute)*time.Minute)
}

// jobID is the id of the job the day's run has.
func jobID(n int) string { return "audit-run-" + day1.AddDate(0, 0, n-1).Format("20060102") }

// leave is the answer the job of day n leaves.
func (r *rig) leave(a Answer) {
	r.t.Helper()
	a.Started = r.now.Format(time.RFC3339Nano)
	data, _ := json.Marshal(a)
	if err := os.MkdirAll(filepath.Join(r.dir, "answer"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "answer", AnswerName), data, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// run is day n's audit: it starts, its job ends with the answer (nil: with none), the pass settles it and the next one acts on it.
func (r *rig) run(n int, a *Answer) {
	r.t.Helper()
	r.at(n, 3, 0)
	r.tick()
	r.finish(n, a)
}

// finish ends day n's job with the answer (nil: with none) and lets two passes settle it and act on it.
func (r *rig) finish(n int, a *Answer) {
	r.t.Helper()
	if _, going := r.jobs.jobs[jobID(n)]; !going {
		r.t.Fatalf("day %d: no job started (records %v, said %v)", n, r.store.results(), r.said)
	}
	if a != nil {
		r.leave(*a)
	}
	j := r.jobs.jobs[jobID(n)]
	zero := 0
	j.State, j.ExitCode = "ended", &zero
	r.jobs.jobs[j.ID] = j
	r.now = r.now.Add(time.Minute)
	r.tick()
	r.tick()
}

func ptr[T any](v T) *T { return &v }

func pass(pr int) *mapcaretaker.Result {
	return &mapcaretaker.Result{Status: mapcaretaker.StatusPR, Branch: "wip/audit-20261219", PR: pr, URL: "https://example.test/pull/1", Head: "abc123",
		Cards: []string{"docs/map/a.md"}, Reviewed: []string{"docs/map/a.md"}, Harness: "opencode", Model: "m", ModelUSD: 0.3}
}
