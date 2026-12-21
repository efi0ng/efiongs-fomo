package reviewdesk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

const (
	marker  = "xyz-review"
	session = "sess[bot]"
	service = "svc[bot]"
	plan    = "acme-9-demo"
	kind    = "review-kind"
	testJob = "widgets-pr-test"
	other   = "gadgets-pr-test" // another project's test kind on the same daemon
)

var (
	t0       = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	errCrash = errors.New("the daemon was killed here")
	settings = fmt.Sprintf("[github]\nmarker = %q\nlogins = [%q, %q]\n", marker, session, service)
)

func head(c byte) string { return strings.Repeat(string(c), 40) }

// world is every fake of one test: the repositories' GitHubs, the job service and the update's guard, and the count of
// calls that lets a test cut the desk short at the n-th one.
type world struct {
	t       *testing.T
	now     time.Time
	hubs    []*hub
	jobs    *fakeJobs
	guard   *fakeGuard
	said    []string
	calls   int
	crashAt int // the call that kills the daemon (0: none)
	stop    bool
}

func newWorld(t *testing.T, repos ...string) *world {
	w := &world{t: t, now: t0}
	w.jobs = &fakeJobs{w: w, jobs: map[string]daemon.Job{}}
	w.guard = &fakeGuard{}
	for _, name := range repos {
		w.hubs = append(w.hubs, &hub{w: w, name: name, bot: service, comments: map[int][]githubapp.Comment{},
			files: map[string]string{"review.toml": settings}})
	}
	return w
}

// step counts a call to a fake: the n-th may be the daemon's last, and none may be made under the update's guard.
func (w *world) step(what string) {
	w.calls++
	if w.guard.held && what != "jobs.Start" {
		w.t.Errorf("%s was called under the update's guard", what)
	}
	if w.crashAt != 0 && w.calls == w.crashAt {
		panic(errCrash)
	}
}

// desk is a desk over the world, as a restarted daemon makes one: it remembers nothing.
func (w *world) desk() *Desk {
	var repos []Repo
	for _, h := range w.hubs {
		repos = append(repos, Repo{Name: h.name, Config: "review.toml", Template: "t.md", GitHub: h})
	}
	d := New(repos, w.jobs, kind, []string{testJob, other}, time.Second)
	d.Now = func() time.Time { return w.now }
	d.Say = func(line string) { w.said = append(w.said, line) }
	d.Stopping = func() bool { return w.stop }
	d.Sleep = func(context.Context, time.Duration) {}
	d.Hold = w.guard.Hold
	return d
}

// pass is one pass of a fresh desk; a crash ends it where it stands.
func (w *world) pass() (line string) {
	defer func() {
		if crash := recover(); crash != nil && crash != errCrash {
			panic(crash)
		}
	}()
	return w.desk().Pass(context.Background())
}

func (w *world) startedJobs() []string { return w.jobs.started }

// hub is one repository's GitHub with one open pull request on branch wip/<plan> at head.
type hub struct {
	w        *world
	name     string
	bot      string
	pulls    []githubapp.Pull
	comments map[int][]githubapp.Comment
	files    map[string]string
	nextID   int64
	hide     string // a started note is not on the pull request when read back
	failPost bool
	failRead bool
	onPost   func(body string) // called when a comment is posted
}

func (h *hub) open(number int, planKey string, tip string) {
	var pr githubapp.Pull
	pr.Number, pr.State = number, "open"
	pr.Head.Ref, pr.Head.SHA, pr.Head.Repo.FullName = "wip/"+planKey, tip, h.name
	h.pulls = append(h.pulls, pr)
}

func (h *hub) post(number int, login, body string) githubapp.Comment {
	h.nextID++
	c := githubapp.Comment{ID: 1000 + h.nextID, Login: login, Body: body, CreatedAt: h.w.now}
	h.comments[number] = append(h.comments[number], c)
	return c
}

func (h *hub) OpenPulls(context.Context) ([]githubapp.Pull, error) {
	h.w.step(h.name + ".OpenPulls")
	if h.failRead {
		return nil, errors.New("GitHub is down")
	}
	return h.pulls, nil
}

func (h *hub) ListComments(_ context.Context, n int) ([]githubapp.Comment, error) {
	h.w.step(h.name + ".ListComments")
	if h.failRead {
		return nil, errors.New("GitHub is down")
	}
	var shown []githubapp.Comment
	for _, c := range h.comments[n] {
		if h.hide == "" || !strings.Contains(c.Body, h.hide) {
			shown = append(shown, c)
		}
	}
	return shown, nil
}

func (h *hub) PostComment(_ context.Context, n int, body string) error {
	h.w.step(h.name + ".PostComment")
	if h.failPost {
		return errors.New("GitHub is down")
	}
	h.post(n, h.bot, body)
	if h.onPost != nil {
		h.onPost(body)
	}
	return nil
}

func (h *hub) DefaultBranchFile(_ context.Context, path string) (string, error) {
	h.w.step(h.name + ".DefaultBranchFile")
	text, ok := h.files[path]
	if !ok {
		return "", errors.New("no such file")
	}
	return text, nil
}

func (h *hub) BotLogin(context.Context) (string, error) { return h.bot, nil }

// marked is the exchange's comment texts, as a session and the service write them.
func marked() prmarker.Marker {
	return prmarker.Marker{Name: marker, Logins: []string{session, service}}
}

// request is a request made by login for the plan at the head.
func (h *hub) request(login, planKey, tip string) githubapp.Comment {
	return h.post(7, login, marked().RequestText(planKey, tip))
}

// result is the run's cost marker, as the review job leaves it.
func (h *hub) result(tip string) {
	h.post(7, service, fmt.Sprintf("Review done.\n\n<!-- %s: {\"head\":%q,\"ran\":true,\"run_id\":\"r1\"} -->", marker, tip))
}

// notes are the bodies of the comments of one login, oldest first.
func (h *hub) notes(login string) []string {
	var out []string
	for _, c := range h.comments[7] {
		if c.Login == login {
			out = append(out, c.Body)
		}
	}
	return out
}

// answers are the "not run" reasons the service posted, with the request each names.
func (h *hub) answers() []string {
	var out []string
	for _, body := range h.notes(service) {
		if _, rest, ok := strings.Cut(body, "**Review: not run: "); ok {
			reason, _, _ := strings.Cut(rest, "**")
			out = append(out, reason)
		}
	}
	return out
}

func (h *hub) started() int { return countMarker(h.notes(service), marker+"-started") }

func countMarker(bodies []string, tag string) int {
	n := 0
	for _, b := range bodies {
		if strings.Contains(b, "<!-- "+tag+":") {
			n++
		}
	}
	return n
}

// fakeJobs is a job service that runs nothing: a test says when a job ends.
type fakeJobs struct {
	w        *world
	jobs     map[string]daemon.Job
	started  []string
	onStart  func(id string)
	getErr   error
	onGet    func(id string)
	listErr  error
	startErr error
	other    []daemon.Job // jobs running that are not reviews
}

func (f *fakeJobs) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	f.w.step("jobs.Start")
	if !f.w.guard.held {
		f.w.t.Errorf("job %s started without the update's guard", id)
	}
	if f.onStart != nil {
		f.onStart(id)
	}
	if f.startErr != nil {
		return daemon.Job{}, f.startErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	f.started = append(f.started, id)
	f.jobs[id] = daemon.Job{ID: id, Kind: kind, State: "running"}
	return f.jobs[id], nil
}

func (f *fakeJobs) Get(_ context.Context, id string) (daemon.Job, error) {
	f.w.step("jobs.Get")
	if f.onGet != nil {
		f.onGet(id)
	}
	if f.getErr != nil {
		return daemon.Job{}, f.getErr
	}
	if j, ok := f.jobs[id]; ok {
		return j, nil
	}
	return daemon.Job{}, daemon.Unknown{Reason: "no record of " + id}
}

func (f *fakeJobs) Running(context.Context) ([]daemon.Job, error) {
	f.w.step("jobs.Running")
	running := append([]daemon.Job{}, f.other...)
	for _, j := range f.jobs {
		if j.State == "running" {
			running = append(running, j)
		}
	}
	return running, f.listErr
}

func (f *fakeJobs) end(id, state, text string) {
	j := f.jobs[id]
	j.State, j.Error = state, text
	f.jobs[id] = j
}

// fakeGuard is the update's guard: it counts how it is taken and given back, and says whether it is held.
type fakeGuard struct {
	holding            bool // an update holds the projects
	holdFrom           int  // the update takes the hold at this call of Hold (0: never)
	calls              int
	held               bool
	acquired, released int
}

func (g *fakeGuard) Hold() (func(), bool) {
	g.calls++
	if g.holding || (g.holdFrom > 0 && g.calls >= g.holdFrom) {
		return nil, true
	}
	g.held = true
	g.acquired++
	return func() { g.held = false; g.released++ }, false
}
