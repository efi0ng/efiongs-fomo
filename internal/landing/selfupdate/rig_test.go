package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// origin is a bare repository whose main has the commits a test makes; clone makes a release copy at one of them.
type origin struct {
	t    *testing.T
	bare string
	work string
}

func newOrigin(t *testing.T) *origin {
	t.Helper()
	root := t.TempDir()
	o := &origin{t: t, bare: filepath.Join(root, "origin.git"), work: filepath.Join(root, "work")}
	git(t, root, "init", "-q", "--bare", "-b", "main", o.bare)
	git(t, root, "clone", "-q", o.bare, o.work)
	git(t, o.work, "checkout", "-q", "-B", "main")
	o.commit("base")
	return o
}

// commit adds a commit on top of main's tip and pushes it: the target moves. It gives the new tip.
func (o *origin) commit(message string) string {
	o.t.Helper()
	if err := os.WriteFile(filepath.Join(o.work, "file"), []byte(message), 0o644); err != nil {
		o.t.Fatal(err)
	}
	git(o.t, o.work, "add", "-A")
	git(o.t, o.work, "commit", "-q", "-m", message)
	git(o.t, o.work, "push", "-q", "origin", "HEAD:refs/heads/main")
	return git(o.t, o.work, "rev-parse", "HEAD")
}

// sideTag tags a commit that is not on main, and pushes the tag only.
func (o *origin) sideTag(tag, base string) {
	o.t.Helper()
	git(o.t, o.work, "checkout", "-q", "-b", "side-"+tag, base)
	if err := os.WriteFile(filepath.Join(o.work, "side"), []byte(tag), 0o644); err != nil {
		o.t.Fatal(err)
	}
	git(o.t, o.work, "add", "-A")
	git(o.t, o.work, "commit", "-q", "-m", tag)
	git(o.t, o.work, "tag", "-a", "-m", tag, tag)
	git(o.t, o.work, "push", "-q", "origin", tag)
	git(o.t, o.work, "checkout", "-q", "main")
}

// clone is a release copy, detached at a commit.
func (o *origin) clone(at string) string {
	dir := filepath.Join(o.t.TempDir(), "copy")
	git(o.t, filepath.Dir(dir), "clone", "-q", o.bare, dir)
	git(o.t, dir, "checkout", "-q", "--detach", at)
	return dir
}

// rig is one updater on fakes: the programs it runs are recorded in calls, and fail says which of them fail.
type rig struct {
	t       *testing.T
	up      *Updater
	dir     string // the daemon's folder
	program string // the start path
	release string // the folder that holds the Factory's release
	calls   []string
	fail    map[string]string // a step (install, fill, check, setup) to its failure text
	placed  map[string]string // checkout to the package a fake install places there
	running []string
	jobs    []daemon.Job
	started map[int][]daemon.Job // the job list from the n-th question to the job service on: a job that started meanwhile
	asked   int
	onAsk   func(n int) // called with the number of the question as the job service is asked
	jobsErr error
	swaps   int
	newest  string // the highest Factory release the host's choice allows
	asks    int    // how many times it was asked
	now     time.Time
	mu      sync.Mutex
}

func (r *rig) log(step string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, step)
}

// Running is the fake job service. A test that changes what it answers while an update runs in another goroutine uses
// setJobs; every field the update goroutine reads here is read under mu.
func (r *rig) Running(context.Context) ([]daemon.Job, error) {
	r.mu.Lock()
	r.asked++
	n, onAsk := r.asked, r.onAsk
	r.mu.Unlock()
	if onAsk != nil {
		onAsk(n)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if jobs, ok := r.started[n]; ok {
		r.jobs = jobs
	}
	return r.jobs, r.jobsErr
}

func (r *rig) setJobs(jobs []daemon.Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs = jobs
}

func (r *rig) exec(_ context.Context, dir string, argv ...string) (int, string) {
	step := "setup"
	switch {
	case len(argv) > 2 && argv[1] == "fomo-agents":
		step = "install"
	case len(argv) > 2 && argv[1] == "daemon":
		step = "check " + argv[len(argv)-1]
	}
	r.log(step)
	key := strings.Fields(step)[0]
	if text, ok := r.fail[step]; ok {
		return 1, text
	} else if text, ok := r.fail[key]; ok {
		return 1, text
	}
	if step == "install" {
		r.writePlaced(dir)
	}
	return 0, ""
}

func (r *rig) writePlaced(checkout string) {
	pkg, ok := r.placed[checkout]
	if !ok {
		return
	}
	fomo := filepath.Join(checkout, ".fomo")
	pin := filepath.Join(fomo, "skills", "efiongs-fomo-map", "scripts")
	if err := os.MkdirAll(pin, 0o755); err != nil {
		r.t.Fatal(err)
	}
	data, _ := json.Marshal(manifest.Manifest{Suite: pkg, Tools: map[string]manifest.Tool{}})
	for path, body := range map[string][]byte{filepath.Join(pin, "tools-manifest.json"): data, filepath.Join(fomo, "placed.json"): []byte(`{"package":"` + pkg + `"}`)} {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *rig) fill(_ context.Context, pin *manifest.Manifest) (string, error) {
	r.log("fill")
	if text, ok := r.fail["fill-missing"]; ok {
		return "", launcher.Missing{Refusal: launcher.Refusal{Msg: text}}
	}
	if text, ok := r.fail["fill"]; ok {
		return "", errors.New(text)
	}
	path := filepath.Join(r.t.TempDir(), "landing-"+pin.Suite)
	return path, os.WriteFile(path, []byte("program "+pin.Suite), 0o755)
}

// newRig makes an updater for the projects (one checkout each, in order), the start path holding "old program" and the
// release folder holding v1.0.0.
func newRig(t *testing.T, checkouts ...string) *rig {
	t.Helper()
	r := &rig{t: t, dir: t.TempDir(), fail: map[string]string{}, placed: map[string]string{}, newest: "v1.0.0", now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	r.program = filepath.Join(r.dir, "landing")
	if err := os.WriteFile(r.program, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	up := &Updater{Dir: r.dir, Daemon: filepath.Join(r.dir, "d.toml"), Program: r.program, Setup: []string{"setup-box"}, Jobs: r,
		Git: landing.ExecGit, Exec: r.exec, Fill: r.fill, Newest: r.newestRelease, Now: func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }, Limits: DefaultLimits,
		Say:        func(string) {},
		RunningNow: func() []string { return r.running },
		OnSwap:     func() { r.swaps++ }}
	for i, c := range checkouts {
		repo := fmt.Sprintf("acme/p%d", i+1)
		up.Projects = append(up.Projects, Project{Repo: repo, Checkout: c, Target: "main"})
		up.Kinds = append(up.Kinds, fmt.Sprintf("p%d-test", i+1))
		r.running = append(r.running, repo)
	}
	r.release = t.TempDir()
	up.Release, r.placed[r.release] = r.release, "v1.0.0"
	r.writePlaced(r.release)
	r.up = up
	return r
}

// eachCopyHoldsTheRelease is a daemon with no release folder, each project's copy holding the release.
func (r *rig) eachCopyHoldsTheRelease(copies ...string) {
	r.up.Release = ""
	for _, c := range copies {
		r.placed[c] = "v1.0.0"
		r.writePlaced(c)
	}
}

func (r *rig) newestRelease(context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asks++
	return r.newest, nil
}

func (r *rig) said() *[]string {
	var lines []string
	r.up.Say = func(s string) { lines = append(lines, s) }
	return &lines
}

// later moves the clock past the look interval.
func (r *rig) later() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(LookEvery + time.Second)
}

func (r *rig) update() bool {
	r.t.Helper()
	ok, err := r.up.Update(context.Background(), false)
	if err != nil {
		r.t.Fatal(err)
	}
	return ok
}

func (r *rig) record() map[string]any {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, ToolsFile))
	if err != nil {
		r.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

func (r *rig) programText() string {
	data, err := os.ReadFile(r.program)
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

func head(t *testing.T, dir string) string { return git(t, dir, "rev-parse", "HEAD") }

func (r *rig) began() {
	r.t.Helper()
	if err := r.up.Begin(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) called(step string) bool {
	for _, c := range r.calls {
		if c == step {
			return true
		}
	}
	return false
}
