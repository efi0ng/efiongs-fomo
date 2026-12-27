package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

const (
	repo      = "acme/widgets"
	owner     = "boss"
	bot       = "xyz-landing[bot]"
	jobKind   = "widgets-pr-test"
	headMark  = "xyz-head-result"
	resultTag = "xyz-landing"
)

var t0 = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func sha(c byte) string { return strings.Repeat(string(c), 40) }

var errCrash = errors.New("the daemon was killed here")

// fakeGitHub is a GitHub in memory: what it holds, and the calls made to it. fail says the next call of an operation
// returns the error (once).
type fakeGitHub struct {
	open         []githubapp.Pull
	merged       []githubapp.Pull
	target       string
	behind       bool
	comments     map[int][]githubapp.Comment
	statuses     map[string][]githubapp.Status // newest first
	fail         map[string]error
	freshReviews []githubapp.Review // what PullReviews answers, when set: reviews that came after the list
	failRead     map[int]error      // ListComments of this number fails (always)
	hang         bool
	nextID       int64
	updates      []int
	posted       []int // the pull requests commented on, in the order
	updateErr    error
	mergeable    *bool
}

func newGitHub() *fakeGitHub {
	return &fakeGitHub{target: sha('b'), comments: map[int][]githubapp.Comment{}, statuses: map[string][]githubapp.Status{}, fail: map[string]error{}, failRead: map[int]error{}}
}

func (g *fakeGitHub) hit(ctx context.Context, op string) error {
	if g.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if err := g.fail[op]; err != nil {
		delete(g.fail, op)
		return err
	}
	return nil
}

func (g *fakeGitHub) OpenPRs(ctx context.Context) ([]githubapp.Pull, error) {
	return g.open, g.hit(ctx, "OpenPRs")
}
func (g *fakeGitHub) RecentMerges(ctx context.Context, _ string) ([]githubapp.Pull, error) {
	return g.merged, g.hit(ctx, "RecentMerges")
}
func (g *fakeGitHub) BranchSHA(ctx context.Context, _ string) (string, error) {
	return g.target, g.hit(ctx, "BranchSHA")
}
func (g *fakeGitHub) Behind(ctx context.Context, _, _ string) (bool, error) {
	return g.behind, g.hit(ctx, "Behind")
}
func (g *fakeGitHub) ApprovalPreserved(ctx context.Context, _ string) (bool, error) {
	return false, g.hit(ctx, "ApprovalPreserved")
}
func (g *fakeGitHub) Pull(ctx context.Context, n int) (githubapp.Pull, error) {
	for _, p := range append(append([]githubapp.Pull{}, g.open...), g.merged...) {
		if p.Number == n {
			p.Mergeable = g.mergeable
			return p, g.hit(ctx, "Pull")
		}
	}
	return githubapp.Pull{}, errors.New("no such pull request")
}
func (g *fakeGitHub) PullReviews(ctx context.Context, n int) ([]githubapp.Review, error) {
	if g.freshReviews != nil {
		return g.freshReviews, nil
	}
	p, err := g.Pull(ctx, n)
	return p.Reviews, err
}
func (g *fakeGitHub) ListComments(ctx context.Context, n int) ([]githubapp.Comment, error) {
	if err := g.failRead[n]; err != nil {
		return nil, err
	}
	return g.comments[n], g.hit(ctx, "ListComments")
}
func (g *fakeGitHub) PostComment(ctx context.Context, n int, body string) error {
	_, err := g.PostCommentAt(ctx, n, body)
	return err
}
func (g *fakeGitHub) PostCommentAt(ctx context.Context, n int, body string) (string, error) {
	if err := g.hit(ctx, "PostComment"); err != nil {
		return "", err
	}
	url := fmt.Sprintf("https://github.test/%s/pull/%d#c%d", repo, n, len(g.comments[n])+1)
	g.posted = append(g.posted, n)
	g.comments[n] = append(g.comments[n], githubapp.Comment{Login: bot, Body: body, CreatedAt: t0, URL: url})
	return url, nil
}
func (g *fakeGitHub) Statuses(ctx context.Context, head string) ([]githubapp.Status, error) {
	return g.statuses[head], g.hit(ctx, "Statuses")
}
func (g *fakeGitHub) PostStatus(ctx context.Context, head, sctx, state, description, url string) error {
	if err := g.hit(ctx, "PostStatus:"+state); err != nil {
		return err
	}
	g.nextID++
	s := githubapp.Status{ID: g.nextID, State: state, Context: sctx, Description: description, TargetURL: url, CreatedAt: t0, Creator: bot}
	g.statuses[head] = append([]githubapp.Status{s}, g.statuses[head]...)
	return nil
}
func (g *fakeGitHub) UpdateBranch(_ context.Context, n int, _ string) error {
	g.updates = append(g.updates, n)
	return g.updateErr
}

// of is the states of the head's statuses, newest first.
func (g *fakeGitHub) of(head string) []string {
	var states []string
	for _, s := range g.statuses[head] {
		states = append(states, s.State+": "+s.Description)
	}
	return states
}

func (g *fakeGitHub) count(n int, contains string) int {
	c := 0
	for _, comment := range g.comments[n] {
		if strings.Contains(comment.Body, contains) {
			c++
		}
	}
	return c
}

// fakeJobs is a job service that runs nothing: a test says when a job ends.
type fakeJobs struct {
	jobs      map[string]Job
	started   []string
	startErr  error
	getErr    error
	listError error
}

func newJobs() *fakeJobs { return &fakeJobs{jobs: map[string]Job{}} }

func (f *fakeJobs) Start(_ context.Context, id, kind string, args ...string) (Job, error) {
	if f.startErr != nil {
		return Job{}, f.startErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	f.started = append(f.started, id)
	f.jobs[id] = Job{ID: id, Kind: kind, State: "running", Args: args}
	return f.jobs[id], nil
}

func (f *fakeJobs) Get(_ context.Context, id string) (Job, error) {
	if f.getErr != nil {
		return Job{}, f.getErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return Job{}, Unknown{"the service has no record of " + id}
}

func (f *fakeJobs) Running(context.Context) ([]Job, error) {
	var running []Job
	for _, j := range f.jobs {
		if j.State == "running" {
			running = append(running, j)
		}
	}
	return running, f.listError
}

func (f *fakeJobs) end(id string, code int) {
	j := f.jobs[id]
	j.State, j.ExitCode = "ended", &code
	f.jobs[id] = j
}

// rig is one project's loop over fakes and a temporary folder, its test on a product box whose job service is the fake
// and whose log store is in memory; restart makes a new Loop of the same state, as a restarted daemon is.
type rig struct {
	t        *testing.T
	dir      string
	gh       *fakeGitHub
	jobs     *fakeJobs
	said     []string
	loop     *Loop
	stop     bool
	asked    []string // the commits the release hook was asked for, in order
	tag      string   // the release in being: the first ask makes it, an ask for a commit it covers gives it back
	made     int
	settings landing.Settings
	records  boxStore
	now      time.Time
}

func facts() queue.Facts {
	return queue.Facts{Target: "main", DraftMarker: "<!-- xyz-submit: draft -->", Owner: owner, AcceptLabel: "accept-flaky",
		Markers: queue.Markers{Result: resultTag, Review: "xyz-review", HeadResult: headMark, LandingBot: bot, SessionBot: "xyz-session[bot]"}}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	key := []byte("a deploy key")
	sum := sha256.Sum256(key)
	write(t, filepath.Join(dir, "key"), string(key))
	write(t, filepath.Join(dir, "proof"), hex.EncodeToString(sum[:])+"\n")
	r := &rig{t: t, dir: filepath.Join(dir, "job"), gh: newGitHub(), jobs: newJobs(), records: boxStore{}, now: t0}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.settings = landing.Settings{DeployKey: filepath.Join(dir, "key"), DeployKeyProof: filepath.Join(dir, "proof")}
	r.restart()
	return r
}

func (r *rig) restart() {
	p := Project{Repo: repo, Dir: r.dir, Kind: jobKind, Facts: facts(), Settings: r.settings, Interval: time.Second, Box: &ProductBox{
		Jobs: &BoxJobs{Box: productBoxName}, Records: r.records, LogPrefix: "widgets", Release: func() string { return "v0.20261226.4" },
		Commits: func(context.Context, int) ([]githubapp.Commit, error) { return nil, nil },
	}}
	l := New(p, r.gh, r.gh, nil)
	l.Jobs = r.jobs // the box's job service, with no broker: it runs nothing and a test says when a job ends
	l.Now = func() time.Time { return r.now }
	l.Say = func(s string) { r.said = append(r.said, s) }
	l.Stopping = func() bool { return r.stop }
	l.Sleep = func(context.Context, time.Duration) {}
	l.Hooks.Release = r.release
	r.loop = l
}

// release is a release hook the way the real one behaves: the newest commit makes a tag that covers the older ones.
func (r *rig) release(_ context.Context, commit string) (*queue.ReleaseEntry, error) {
	r.asked = append(r.asked, commit)
	if r.tag == "" {
		r.made++
		r.tag = fmt.Sprintf("v1.%d.0", r.made)
	}
	return &queue.ReleaseEntry{Tag: r.tag}, nil
}

func (r *rig) pass() error { return r.loop.Pass(context.Background()) }

func (r *rig) mustPass() {
	r.t.Helper()
	if err := r.pass(); err != nil {
		r.t.Fatalf("pass: %v", err)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) exists(name string) bool {
	_, err := os.Stat(filepath.Join(r.dir, name))
	return err == nil
}

// approved is an open pull request the owner approved at its head, with auto-merge on.
func approved(number int, head string) githubapp.Pull {
	var p githubapp.Pull
	p.Number, p.State, p.CreatedAt = number, "open", t0.Add(-3*time.Hour)
	p.Head.SHA, p.Head.Ref, p.Head.Repo.FullName = head, fmt.Sprintf("wip/plan-%d", number), repo
	p.Base.Ref = "main"
	p.AutoMerge = &struct{}{}
	var review githubapp.Review
	review.ID, review.State, review.CommitID, review.SubmittedAt = int64(number), "APPROVED", head, t0.Add(-time.Hour)
	review.User.Login = owner
	p.Reviews = []githubapp.Review{review}
	return p
}

// mergedAs is a pull request GitHub merged as the commit, at the time.
func mergedAs(number int, head, commit string, at time.Time) githubapp.Pull {
	p := approved(number, head)
	p.State, p.MergedAt, p.MergeCommitSHA = "closed", at, commit
	return p
}

// counted is a job's result for the head and base that counts as a pass.
func counted(head, base string) map[string]any {
	return map[string]any{"outcome": "tested", "exit_status": 0, "branch_head": head, "base": base, "result_read": true,
		"tree": sha('e'), "scope": "full", "run_id": "run-1", "cost_usd": 0.5, "kind": "pod", "target": "main"}
}

// result is the record the job's run keeps in the log store.
func (r *rig) result(job string, doc map[string]any) {
	r.t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		r.t.Fatal(err)
	}
	req, err := boxjob.ParseArgs(r.jobs.jobs[job].Args)
	if err != nil {
		r.t.Fatalf("the job %s was not started with a request: %v", job, err)
	}
	r.records[boxjob.RecordKey(req.RunID())] = string(data)
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
