package check

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

// The test binary stands for the project's command on every system: run again with FAKE_CHECK set, it prints
// FAKE_CHECK_OUT and exits with FAKE_CHECK_EXIT.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_CHECK") == "1" {
		fmt.Print(os.Getenv("FAKE_CHECK_OUT"))
		fmt.Fprint(os.Stderr, "the command's own words\nits last line")
		code := 0
		fmt.Sscan(os.Getenv("FAKE_CHECK_EXIT"), &code)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

const checkName = "watch"

// found is what a command prints for a finding, or for none when key is empty.
func found(summary, key, title, text string) string {
	out := map[string]any{"summary": summary}
	if key != "" {
		out["finding"] = map[string]string{"key": key, "title": title, "text": text}
	}
	data, _ := json.Marshal(out)
	return string(data)
}

type memStore struct {
	objects map[string]string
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
func (m *memStore) Put(_ context.Context, key, text string) error { m.objects[key] = text; return nil }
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

// tracker is a Linear with the issues open in it; down says it does not answer.
type tracker struct {
	open    []suite.Issue
	created []suite.Issue
	down    error
}

func (k *tracker) Open(context.Context) ([]suite.Issue, error) { return k.open, k.down }
func (k *tracker) Create(_ context.Context, title, text string) (string, error) {
	if k.down != nil {
		return "", k.down
	}
	id := fmt.Sprintf("ACME-%d", 10+len(k.created))
	issue := suite.Issue{Identifier: id, Title: title, Text: title + "\n" + text}
	k.created, k.open = append(k.created, issue), append(k.open, issue)
	return id, nil
}
func (*tracker) Comment(context.Context, string, string) error { return errors.New("not used") }
func (*tracker) Relate(context.Context, string, string) error  { return errors.New("not used") }

// jobs is the job service: a job runs the check at once, as the job command does, with the clock the test keeps.
type jobs struct {
	w    *world
	jobs map[string]daemon.Job
	idle bool // the job leaves nothing
}

func (j *jobs) Start(ctx context.Context, id, kind string, args ...string) (daemon.Job, error) {
	if !j.idle {
		c := queue.Check{Name: checkName, Command: []string{os.Args[0]}}
		if err := Do(ctx, landing.ExecRunner, c, j.w.release, j.w.dir, os.Environ(), func() time.Time { return j.w.now }); err != nil {
			return daemon.Job{}, err
		}
	}
	zero := 0
	job := daemon.Job{ID: id, Kind: kind, State: "ended", ExitCode: &zero, Started: j.w.now}
	j.jobs[id] = job
	return job, nil
}
func (j *jobs) Get(_ context.Context, id string) (daemon.Job, error) {
	if job, ok := j.jobs[id]; ok {
		return job, nil
	}
	return daemon.Job{}, daemon.Unknown{}
}
func (*jobs) Running(context.Context) ([]daemon.Job, error) { return nil, nil }

// world is one project's daemon with a check named "watch" scheduled once a day.
type world struct {
	t       *testing.T
	dir     string // the project's job folder
	release string
	now     time.Time
	store   *memStore
	tracker *tracker
	jobs    *jobs
	task    *Task
	sched   *schedule.Scheduler
	said    []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), release: t.TempDir(), store: &memStore{objects: map[string]string{}}, tracker: &tracker{},
		now: time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)}
	w.jobs = &jobs{w: w, jobs: map[string]daemon.Job{}}
	t.Setenv("FAKE_CHECK", "1")
	w.task = New(checkName, w.dir, w.tracker)
	w.task.Say = func(line string) { w.said = append(w.said, line) }
	w.sched = schedule.New([]daemon.Schedule{{Name: checkName, Kind: "watch-run", Days: 1, Task: daemon.TaskCheck + checkName}}, ".", filepath.Join(w.dir, "records"), w.store, w.jobs)
	w.sched.Tasks = map[string]schedule.Task{checkName: w.task}
	w.sched.Now = func() time.Time { return w.now }
	w.sched.Say = func(line string) { w.said = append(w.said, line) }
	return w
}

// day runs one day of the schedule: the command prints out and exits with code. It returns the lines the daemon said.
func (w *world) day(n int, out string, code int) string {
	w.t.Helper()
	w.now = time.Date(2026, 12, n, 4, 0, 0, 0, time.UTC)
	w.t.Setenv("FAKE_CHECK_OUT", out)
	w.t.Setenv("FAKE_CHECK_EXIT", fmt.Sprint(code))
	var lines []string
	for range 2 { // the first pass starts the job, the second settles it
		line, _ := w.sched.Tick(context.Background())
		lines = append(lines, line)
	}
	return strings.Join(lines, "|")
}

// last is the newest record of the schedule.
func (w *world) last() map[string]any {
	w.t.Helper()
	var keys []string
	for key := range w.store.objects {
		if strings.HasPrefix(key, path.Join("sweeps", checkName)+"/") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		w.t.Fatal("no record")
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(w.store.objects[keys[len(keys)-1]]), &d); err != nil {
		w.t.Fatal(err)
	}
	return d
}

func (w *world) state() state { return w.task.load() }
