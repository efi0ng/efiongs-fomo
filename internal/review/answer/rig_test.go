package answer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/reviewdesk"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

const (
	marker  = "xyz-review"
	session = "sess[bot]"
	service = "svc[bot]"
	plan    = "acme-9-demo"
	modelK  = "model-key-VALUE-1234567890"
	link    = "https://logs.example/progress/acme-9-demo/snap.md?sig=PRIVATE-SIGNATURE-ABC"
)

// deployKey is a multi-line key: a tool may print it one line at a time.
var deployKey = "-----BEGIN KEY-----\nAAAAAAAAAAAAAAAAAAAAAAAA\nBBBBBBBBBBBBBBBBBBBBBBBB\n-----END KEY-----"

var t0 = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func head(c byte) string { return strings.Repeat(string(c), 40) }

// settingsText is the repository's review settings on its default branch, with a bot named by a mark.
func settingsText(cap string) string {
	return fmt.Sprintf("model = \"m\"\nmodel_key_env = \"MODEL_KEY_X\"\ndeploy_key_env = \"DEPLOY_KEY_X\"\nmodel_cap_usd = %s\nrecord_dir = \"rec\"\n[model_login]\nsubject = \"models.login\"\n[git]\nrepo_url = \"https://example.test/acme/widgets.git\"\n[store]\nprefix = \"ci-logs/catching\"\n[github]\nmarker = %q\nlogins = [\"@DEV@\", %q]\n",
		cap, marker, service)
}

const templates = "# Review\n\n## Review prompt template\n\n```\nReview <branch>.\nPlan: <the plan's description>\nSteps: <each step's text and evidence plan>\nLog: <the progress log's path>\n```\n\n## Triage prompt template\n\n```\nTriage.\n```\n"

// world is every fake of one test.
type world struct {
	t        *testing.T
	now      time.Time
	hubs     []*hub
	job      *Job
	said     []string
	reviews  []call
	uploads  []string
	uploaded map[string]string // upload prefix -> the file names and texts at upload time
	seen     map[string]string // the prompt and config files as the review found them: the job removes them when it is done
	records  string            // the record_dir of the settings the last review was given
	posted   []string          // the cost comments and answers, in the order posted

	// what the fakes do
	code       int                                                   // the review's exit status
	writes     func(w *world, args map[string]string) *result.Result // the result the review leaves (nil: none)
	output     string                                                // what the review prints
	onReview   func(args map[string]string)
	afterRun   func(args map[string]string) // after the result is written
	progress   landing.Result
	progressOK bool
	storeErr   error
	linearErr  error
	onLinear   func()
	commands   [][]string
}

type call struct {
	dir  string
	args map[string]string
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, now: t0, uploaded: map[string]string{}, seen: map[string]string{}, progressOK: true, progress: landing.Result{Stdout: link + "\n"}}
	h := &hub{w: w, name: "acme/widgets", comments: map[int][]githubapp.Comment{},
		files: map[string]string{"review.toml": settingsText("0.5"), "docs/review.md": templates}}
	w.hubs = append(w.hubs, h)
	h.open(7, plan, head('a'))
	w.job = &Job{
		Repos: []reviewdesk.Repo{{Name: h.name, Config: "review.toml", Template: "docs/review.md", GitHub: h}},
		Marks: map[string]string{"DEV": session}, Dir: t.TempDir(), Progress: []string{"/bin/progress", "link"},
		Plans: func() (Plans, error) { return fakePlans{w}, nil },
		Keys:  func(string) []string { return []string{modelK, deployKey} },
		Store: fakeStore{w}, Review: w.reviewRun, Git: func(context.Context, string, ...string) (int, string) { return 0, "" },
		Say: func(line string) { w.said = append(w.said, line) },
	}
	w.job.Run = func(_ context.Context, c landing.Command) landing.Result {
		w.commands = append(w.commands, c.Argv)
		if !w.progressOK {
			return landing.Result{Code: -1, Err: errors.New("no such program")}
		}
		return w.progress
	}
	w.writes = func(w *world, args map[string]string) *result.Result { return w.ranResult(args) }
	return w
}

func (w *world) hub() *hub { return w.hubs[0] }

// ranResult is a review that ran: its record is in the folder, scrubbed by the tool of its own keys only.
func (w *world) ranResult(args map[string]string) *result.Result {
	r := &result.Result{Plan: plan, Branch: "wip/" + plan, Head: args["--head"], RunID: "20261219-110000-review-" + plan + "-" + args["--head"][:7],
		Model: "m", Ran: true, Published: true}
	r.Counts.Confirmed, r.Counts.Correctness = 1, 2
	r.Cost.ChargedUSD, r.Cost.ModelUSD = 0.3, 0.2
	return r
}

// reviewRun is the fake `review run`: it checks nothing of the command itself, it says what it was given and leaves a result
// and a record as the tool does.
func (w *world) reviewRun(_ context.Context, dir string, args []string, log io.Writer) int {
	given := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		given[args[i]] = args[i+1]
	}
	w.reviews = append(w.reviews, call{dir, given})
	for _, name := range []string{"--prompt", "--triage-prompt", "--config"} {
		data, _ := os.ReadFile(given[name])
		w.seen[given[name]] = string(data)
	}
	if w.onReview != nil {
		w.onReview(given)
	}
	fmt.Fprint(log, w.output)
	if res := w.writes(w, given); res != nil {
		var settings struct {
			RecordDir string `toml:"record_dir"`
		}
		_, err := toml.Decode(w.seen[given["--config"]], &settings)
		must(w.t, err)
		if w.records = settings.RecordDir; !filepath.IsAbs(w.records) {
			w.records = filepath.Join(dir, w.records)
		}
		folder := filepath.Join(w.records, res.RunID)
		if res.Published {
			must(w.t, os.MkdirAll(folder, 0o755))
			prompt, _ := os.ReadFile(given["--prompt"])
			must(w.t, os.WriteFile(filepath.Join(folder, "review.md"), prompt, 0o644))
			must(w.t, os.WriteFile(filepath.Join(folder, "harness.out"), []byte("the model saw "+deployKey+" and "+modelK+"\n"), 0o644))
		}
		data, _ := json.Marshal(res)
		must(w.t, os.WriteFile(given["--result"], data, 0o644))
		if w.afterRun != nil {
			w.afterRun(given)
		}
	}
	return w.code
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fakeStore is the log store: it keeps the texts of the files at the moment of the upload.
type fakeStore struct{ w *world }

func (s fakeStore) PutDir(_ context.Context, prefix, folder string) error {
	if s.w.storeErr != nil {
		return s.w.storeErr
	}
	var all []string
	_ = filepath.WalkDir(folder, func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			data, _ := os.ReadFile(path)
			all = append(all, filepath.Base(path)+"="+string(data))
		}
		return nil
	})
	s.w.uploads = append(s.w.uploads, prefix)
	s.w.uploaded[prefix] = strings.Join(all, "\n")
	return nil
}

// fakePlans is a stand-in Linear: the plan and its steps.
type fakePlans struct{ w *world }

func (p fakePlans) Show(id string) (*linear.Object, error) {
	if p.w.onLinear != nil {
		p.w.onLinear()
	}
	if p.w.linearErr != nil {
		return nil, p.w.linearErr
	}
	doc := map[string]string{
		"ACME-9": `{"identifier":"ACME-9","title":"Demo","description":"The plan text.\n","children":{"nodes":[
			{"identifier":"ACME-10","title":"Step 1: first"},{"identifier":"ACME-11","title":"Not a step"},{"identifier":"ACME-12","title":"Step 2: second"}]}}`,
		"ACME-10": `{"identifier":"ACME-10","title":"Step 1: first","description":"Do the first.\n"}`,
		"ACME-12": `{"identifier":"ACME-12","title":"Step 2: second","description":"Do the second."}`,
	}[id]
	if doc == "" {
		return nil, errors.New("unknown issue: " + id)
	}
	v, err := linear.Decode(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	return v.(*linear.Object), nil
}

// hub is the repository's GitHub with one open pull request.
type hub struct {
	w        *world
	name     string
	pulls    []githubapp.Pull
	comments map[int][]githubapp.Comment
	files    map[string]string
	nextID   int64
	failPost func(body string) error // an error for a comment, or nil
	pullErr  error                   // OpenPulls fails
}

func (h *hub) open(number int, planKey, tip string) {
	var pr githubapp.Pull
	pr.Number, pr.State = number, "open"
	pr.Head.Ref, pr.Head.SHA, pr.Head.Repo.FullName = "wip/"+planKey, tip, h.name
	h.pulls = append(h.pulls, pr)
}

func (h *hub) post(number int, login, body string) githubapp.Comment {
	h.nextID++
	h.w.now = h.w.now.Add(time.Second)
	c := githubapp.Comment{ID: 1000 + h.nextID, Login: login, Body: body, CreatedAt: h.w.now}
	h.comments[number] = append(h.comments[number], c)
	return c
}

func (h *hub) OpenPulls(context.Context) ([]githubapp.Pull, error) { return h.pulls, h.pullErr }

func (h *hub) ListComments(_ context.Context, n int) ([]githubapp.Comment, error) {
	return h.comments[n], nil
}

func (h *hub) PostComment(_ context.Context, n int, body string) error {
	if h.failPost != nil {
		if err := h.failPost(body); err != nil {
			return err
		}
	}
	h.w.posted = append(h.w.posted, body)
	h.post(n, service, body)
	return nil
}

func (h *hub) DefaultBranchFile(_ context.Context, path string) (string, error) {
	text, ok := h.files[path]
	if !ok {
		return "", errors.New("no such file")
	}
	return text, nil
}

func (h *hub) BotLogin(context.Context) (string, error) { return service, nil }

func marked() prmarker.Marker {
	return prmarker.Marker{Name: marker, Logins: []string{session, service}}
}

// request makes the request of a session and the service's started note for it: a started request, the job's own.
func (h *hub) startedRequest(planKey, tip string) githubapp.Comment {
	c := h.post(7, session, marked().RequestText(planKey, tip))
	h.post(7, service, marked().StartedText(tip))
	return c
}

// answers are the "not run" reasons the service posted.
func (h *hub) answers() []string {
	var out []string
	for _, c := range h.comments[7] {
		if _, rest, ok := strings.Cut(c.Body, "**Review: not run: "); ok && c.Login == service {
			reason, _, _ := strings.Cut(rest, "**")
			out = append(out, reason)
		}
	}
	return out
}

// costs are the service's cost comments (the marker itself, not a note).
func (h *hub) costs() []string {
	var out []string
	for _, c := range h.comments[7] {
		if c.Login == service && strings.Contains(c.Body, "<!-- "+marker+": ") {
			out = append(out, c.Body)
		}
	}
	return out
}

func (w *world) everythingSaid() string { return strings.Join(w.said, "\n") }

// kept is every text the job left in public or kept for the record: comments, what it said, the uploaded record, the log and
// the comment kept beside the result.
func (w *world) kept() string {
	all := []string{w.everythingSaid(), strings.Join(w.posted, "\n")}
	for _, up := range w.uploaded {
		all = append(all, up)
	}
	_ = filepath.WalkDir(filepath.Join(w.job.Dir, "tmp", "review"), func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && !strings.Contains(path, "prompts") {
			data, _ := os.ReadFile(path)
			all = append(all, string(data))
		}
		return nil
	})
	return strings.Join(all, "\n")
}

// flipHub changes a file of the repository once the call count passes `after`, so a test can change the settings between
// the job's first and second read.
type flipHub struct {
	*hub
	calls *int
	after int
	to    func(*world)
	w     *world
	orig  string
}

func (f *flipHub) DefaultBranchFile(ctx context.Context, path string) (string, error) {
	if path == "review.toml" {
		*f.calls++
		if *f.calls >= f.after {
			f.to(f.w)
		}
	}
	return f.hub.DefaultBranchFile(ctx, path)
}

// textPlans is a Linear that shows one issue, whatever the id.
type textPlans string

func (p textPlans) Show(string) (*linear.Object, error) {
	v, err := linear.Decode(strings.NewReader(string(p)))
	if err != nil {
		return nil, err
	}
	return v.(*linear.Object), nil
}
