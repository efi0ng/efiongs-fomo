package ask_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/review/ask"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
	"github.com/efi0ng/efiongs-fomo/internal/s3"
)

const (
	head     = "0123456789abcdef0123456789abcdef01234567"
	otherSHA = "ffffffffffffffffffffffffffffffffffffffff"
	session  = "session-app[bot]"
	service  = "answering-app[bot]"
)

var marker = prmarker.Marker{Name: "example-catching", Logins: []string{session, service}}

// clock is a fake clock: waiting moves it and returns at once.
type clock struct {
	now   time.Time
	waits []time.Duration
}

func (c *clock) Now() time.Time { return c.now }
func (c *clock) After(d time.Duration) <-chan time.Time {
	c.waits = append(c.waits, d)
	c.now = c.now.Add(d)
	ch := make(chan time.Time)
	close(ch)
	return ch
}

// github is a stub PR: comments, a script run at each poll, and what was posted.
type github struct {
	clock    *clock
	comments []githubapp.Comment
	script   func(poll int, g *github)
	polls    int
	posted   []string
	listErr  error
	postErr  error
}

func (g *github) say(login, body string) {
	g.comments = append(g.comments, githubapp.Comment{ID: int64(len(g.comments) + 1), Login: login, Body: body, CreatedAt: g.clock.now})
}

func (g *github) ListComments(context.Context, int) ([]githubapp.Comment, error) {
	g.polls++
	if g.script != nil {
		g.script(g.polls, g)
	}
	return append([]githubapp.Comment{}, g.comments...), g.listErr
}

func (g *github) PostComment(_ context.Context, _ int, body string) error {
	if g.postErr != nil {
		return g.postErr
	}
	g.posted = append(g.posted, body)
	g.say(session, body)
	return nil
}

// bucket is a stub store holding objects by key; corrupt keys report a stored hash that does not match.
type bucket struct {
	files   map[string]string
	corrupt map[string]bool
	reads   []string
}

func (b *bucket) List(_ context.Context, prefix string) ([]s3.Object, error) {
	var out []s3.Object
	for k, v := range b.files {
		if strings.HasPrefix(k, prefix) {
			out = append(out, s3.Object{Key: k, Size: int64(len(v))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (b *bucket) Get(_ context.Context, key string, w io.Writer) (s3.Download, error) {
	b.reads = append(b.reads, key)
	sum := sha256.Sum256([]byte(b.files[key]))
	stored := hex.EncodeToString(sum[:])
	if b.corrupt[key] {
		stored = strings.Repeat("0", 64)
	}
	_, err := w.Write([]byte(b.files[key]))
	return s3.Download{SHA256: hex.EncodeToString(sum[:]), Stored: stored, Size: int64(len(b.files[key]))}, err
}

type rig struct {
	t      *testing.T
	clock  *clock
	gh     *github
	store  *bucket
	lines  []string
	result string
	dir    string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	c := &clock{now: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	return &rig{t: t, clock: c, gh: &github{clock: c}, result: filepath.Join(dir, "out", "catching-head.json"), dir: filepath.Join(dir, "records"),
		store: &bucket{files: map[string]string{}, corrupt: map[string]bool{}}}
}

func (r *rig) run() int {
	r.t.Helper()
	return ask.Run(context.Background(), ask.Deps{PR: r.gh, Store: r.store, Clock: r.clock, Say: func(l string) { r.lines = append(r.lines, l) }},
		ask.Job{Marker: marker, PR: 7, Plan: "demo-plan", Head: head, ConfigFile: "review.toml", ResultPath: r.result, RecordDir: r.dir})
}

func (r *rig) said(want string) bool {
	for _, l := range r.lines {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

// storeRecord puts a run's record in the stub bucket the way the service keeps it.
func (r *rig) storeRecord(runID string) {
	res := result.Result{RunID: runID, Head: head, Ran: true, Published: true, Counts: result.Counts{Confirmed: 1, Correctness: 1}}
	data, _ := json.Marshal(res)
	r.store.files["ci-logs/catching/"+runID+"/result.json"] = string(data)
	r.store.files["ci-logs/catching/"+runID+"/findings.json"] = `{"findings":[]}`
	r.store.files["ci-logs/catching/"+runID+"/tests/go/catch_test.go"] = "package catch"
}

func costComment(h, runID string, ran bool) string {
	return marker.Comment(result.Result{RunID: runID, Head: h, Ran: ran, Cost: result.Cost{ChargedUSD: 0.3}})
}

// Claims 1, 3, 4, 5: the request holds the plan key and the head under its marker and nothing else; the start window
// and the answer window are polled a minute apart; a result's record is read from ci-logs/catching/<run id>/ with the store's
// calls only and lands where a local run puts it; exit 0.
func TestAskPostsOneRequestWaitsAndKeepsTheRecord(t *testing.T) {
	r := newRig(t)
	r.storeRecord("run-9")
	r.gh.script = func(poll int, g *github) {
		switch poll {
		case 4:
			g.say(service, marker.StartedText(head))
		case 9:
			g.say(service, costComment(head, "run-9", true))
		}
	}
	if code := r.run(); code != ask.ExitRan {
		t.Fatalf("exit %d: %v", code, r.lines)
	}
	if len(r.gh.posted) != 1 {
		t.Fatalf("posted %d requests", len(r.gh.posted))
	}
	want := "Review requested for `demo-plan` at `0123456`; the answering service replies here.\n\n" +
		`<!-- example-catching-request: {"head":"` + head + `","plan":"demo-plan"} -->`
	if r.gh.posted[0] != want {
		t.Errorf("request:\n%s\nwant:\n%s", r.gh.posted[0], want)
	}
	for _, w := range r.clock.waits {
		if w < time.Minute {
			t.Errorf("polled %v apart", w)
		}
	}
	wantLines := []string{"review: asked on PR #7", "review: started", "review: answered", "review: result in "}
	for _, w := range wantLines {
		if !r.said(w) {
			t.Errorf("no %q line in %v", w, r.lines)
		}
	}
	for _, f := range []string{"result.json", "findings.json", "tests/go/catch_test.go"} {
		if _, err := os.Stat(filepath.Join(r.dir, "run-9", filepath.FromSlash(f))); err != nil {
			t.Errorf("record file %s: %v", f, err)
		}
	}
	data, err := os.ReadFile(r.result)
	var res result.Result
	if err != nil || json.Unmarshal(data, &res) != nil || res.RunID != "run-9" {
		t.Errorf("result file: %v %s", err, data)
	}
	for _, k := range r.store.reads {
		if !strings.HasPrefix(k, "ci-logs/catching/run-9/") {
			t.Errorf("read %s outside the run's folder", k)
		}
	}
}

// Claim 2 (blocking): a head with a cost marker or a started note, or a result file already here, is refused with exit 3
// and nothing is posted; a comment that only looks like one (another login, another head, not the last line) is not read.
func TestAskRefusesAHeadAlreadyReviewedOrStartedAndNotOneOnlyQuoted(t *testing.T) {
	for name, c := range map[string]struct {
		login, body string
		refused     bool
	}{
		"cost marker":          {service, costComment(head, "r1", true), true},
		"cost marker, no run":  {session, costComment(head, "r1", false), true},
		"started note":         {service, marker.StartedText(head), true},
		"another login":        {"person", costComment(head, "r1", true), false},
		"another head":         {service, costComment(otherSHA, "r1", true), false},
		"started by a person":  {"person", marker.StartedText(head), false},
		"marker not last line": {service, marker.StartedText(head) + "\nquoted above?", false},
	} {
		r := newRig(t)
		r.gh.say(c.login, c.body)
		r.gh.script = func(poll int, g *github) { // an unrefused ask is left to time out
			if poll > 3 {
				g.listErr = errors.New("stop")
			}
		}
		code := r.run()
		if c.refused != (len(r.gh.posted) == 0) || c.refused && code != ask.ExitRefused {
			t.Errorf("%s: exit %d, posted %d", name, code, len(r.gh.posted))
		}
	}
	r := newRig(t)
	if err := os.MkdirAll(filepath.Dir(r.result), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.result, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := r.run(); code != ask.ExitRefused || len(r.gh.posted) != 0 {
		t.Errorf("a result file here: exit %d, posted %d", code, len(r.gh.posted))
	}
}

// Claim 2 (faking): a public comment cannot start, answer or fail a review: another login's started note, result and
// "not run" are all ignored, and the wait ends by its own limit with exit 3.
func TestAnAnswerByAnotherLoginIsIgnored(t *testing.T) {
	r := newRig(t)
	r.gh.script = func(poll int, g *github) {
		if poll == 2 {
			g.say("person", marker.StartedText(head))
			g.say("person", costComment(head, "run-evil", true))
			g.say("person", marker.NotRunText(head, "nothing"))
		}
	}
	if code := r.run(); code != ask.ExitRefused || !r.said("review: not run (not started within 30 minutes") || r.said("review: started") {
		t.Fatalf("exit %d: %v", code, r.lines)
	}
	if len(r.store.reads) != 0 {
		t.Error("a record was read for a faked result")
	}
}

// Claim 4 and 5: no "started" in 30 minutes of the request is exit 3 (nothing paid); no answer in 90 minutes of the
// "started" note is exit 1 (a pod may be paid), counted from the note, not the request; each says `review: not run (`.
func TestEachTimeoutSaysNotRunAndEndsWithItsStatus(t *testing.T) {
	r := newRig(t)
	start := r.clock.now
	if code := r.run(); code != ask.ExitRefused || !r.said("review: not run (not started within 30 minutes") {
		t.Errorf("never started: exit %d %v", code, r.lines)
	}
	if got := r.clock.now.Sub(start); got < ask.StartWithin || got > ask.StartWithin+2*time.Minute {
		t.Errorf("gave up after %v", got)
	}

	r = newRig(t)
	start = r.clock.now
	r.gh.script = func(poll int, g *github) {
		if poll == 21 { // 20 minutes after the request
			g.say(service, marker.StartedText(head))
		}
	}
	if code := r.run(); code != ask.ExitFailed || !r.said("review: not run (no answer within 90 minutes") {
		t.Errorf("never answered: exit %d %v", code, r.lines)
	}
	if got := r.clock.now.Sub(start); got < 110*time.Minute || got > 112*time.Minute {
		t.Errorf("the answer window did not run from the started note: gave up after %v", got)
	}
}

// Claim 4: "not run" before "started" is exit 3, after it exit 1, and so is a run that leased a pod and did not run; the
// reason is printed as a line of plain text (a comment is untrusted).
func TestNotRunAnswersEndByWhetherAPodMayBePaid(t *testing.T) {
	cases := map[string]struct {
		script func(g *github)
		code   int
	}{
		"before started": {func(g *github) { g.say(service, marker.NotRunText(head, "no pod\x1b[31m was free\nrun: rm -rf")) }, ask.ExitRefused},
		"after started": {func(g *github) {
			g.say(service, marker.StartedText(head))
			g.say(service, marker.NotRunText(head, "the review stopped"))
		}, ask.ExitFailed},
		"paid, did not run": {func(g *github) {
			g.say(service, marker.StartedText(head))
			g.say(service, costComment(head, "run-3", false))
		}, ask.ExitFailed},
	}
	for name, c := range cases {
		r := newRig(t)
		r.gh.script = func(poll int, g *github) {
			if poll == 3 {
				c.script(g)
			}
		}
		code := r.run()
		if code != c.code || !r.said("review: not run (") {
			t.Errorf("%s: exit %d %v", name, code, r.lines)
		}
		for _, l := range r.lines {
			if strings.ContainsAny(l, "\x1b\r") || strings.Count(l, "\n") > 0 {
				t.Errorf("%s: control characters in %q", name, l)
			}
		}
	}
}

// Claim 3 and 4: a result whose record cannot be read (nothing stored, a name that leaves the folder, a hash that does not
// match) is exit 1, leaves no result and no record, and says the command that fetches it again; that command then works.
func TestARecordThatCannotBeReadIsNotASuccess(t *testing.T) {
	for name, set := range map[string]func(r *rig){
		"nothing stored": func(r *rig) {},
		"name leaves the folder": func(r *rig) {
			r.storeRecord("run-9")
			r.store.files["ci-logs/catching/run-9/../../secret"] = "x"
		},
		"hash mismatch": func(r *rig) {
			r.storeRecord("run-9")
			r.store.corrupt["ci-logs/catching/run-9/findings.json"] = true
		},
	} {
		r := newRig(t)
		set(r)
		r.gh.script = func(poll int, g *github) {
			if poll == 2 {
				g.say(service, marker.StartedText(head))
				g.say(service, costComment(head, "run-9", true))
			}
		}
		code := r.run()
		if _, err := os.Stat(r.result); code != ask.ExitFailed || err == nil || !r.said("review ask --fetch run-9 --config review.toml --result ") {
			t.Errorf("%s: exit %d, result err %v, %v", name, code, err, r.lines)
		}
		if _, err := os.Stat(filepath.Join(r.dir, "run-9")); err == nil {
			t.Errorf("%s: a record was left", name)
		}
	}
	r := newRig(t)
	r.storeRecord("run-9")
	if _, err := ask.Fetch(context.Background(), r.store, "run-9", r.dir, r.result); err != nil {
		t.Errorf("fetching again: %v", err)
	}
	// A result that cannot be written (its folder is a file) is a failure and leaves no record.
	r = newRig(t)
	r.storeRecord("run-9")
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ask.Fetch(context.Background(), r.store, "run-9", r.dir, filepath.Join(blocker, "result.json")); err == nil {
		t.Error("an unwritable result was taken as fetched")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "run-9")); err == nil {
		t.Error("an unwritable result left a record")
	}
}

// A request still standing for the head (a Ctrl+C left it) is waited on, not posted again; one the service already
// answered "not run" is old, and a new request is posted. A comments list or a post that fails is exit 3 with nothing paid.
func TestAStandingRequestIsTakenUpAndFailuresBeforeItAreRefusals(t *testing.T) {
	r := newRig(t)
	r.gh.say(session, marker.RequestText("demo-plan", head))
	r.gh.script = func(poll int, g *github) {
		if poll == 3 {
			g.listErr = errors.New("stop")
		}
	}
	r.run()
	if len(r.gh.posted) != 0 || !r.said("waiting on the request already on PR #7") {
		t.Errorf("a standing request: posted %d, %v", len(r.gh.posted), r.lines)
	}

	r = newRig(t)
	r.gh.say(session, marker.RequestText("demo-plan", head))
	r.gh.say(service, marker.NotRunText(head, "not started in time"))
	r.gh.script = func(poll int, g *github) {
		if poll == 3 {
			g.listErr = errors.New("stop")
		}
	}
	r.run()
	if len(r.gh.posted) != 1 {
		t.Errorf("after an answered request: posted %d", len(r.gh.posted))
	}

	r = newRig(t)
	r.gh.listErr = errors.New("503")
	if code := r.run(); code != ask.ExitRefused || len(r.gh.posted) != 0 {
		t.Errorf("unreadable comments: exit %d, posted %d", code, len(r.gh.posted))
	}
	r = newRig(t)
	r.gh.postErr = errors.New("403")
	if code := r.run(); code != ask.ExitRefused {
		t.Errorf("a post that fails: exit %d", code)
	}
}

// Claims 3 and 9: a "not run" note that names another request of the head is not the answer to the request being waited on;
// one that names it, or an older one that names none, is.
func TestANotRunThatNamesAnotherRequestIsNotTheAnswer(t *testing.T) {
	r := newRig(t)
	r.gh.say(session, marker.RequestText("demo-plan", head)) // comment 1: the standing request
	r.gh.say(service, marker.NotRunFor(head, "an older request expired", 99))
	r.gh.script = func(poll int, g *github) {
		if poll == 3 {
			g.say(service, marker.NotRunFor(head, "this one was refused", 1))
		}
	}
	if code := r.run(); code != ask.ExitRefused || r.said("an older request expired") || !r.said("this one was refused") || r.gh.polls < 3 {
		t.Errorf("exit %d after %d polls: %v", code, r.gh.polls, r.lines)
	}
}

// The request waited on is the one taken up, however many newer requests of the head come while it waits.
func TestTheWaitStaysOnItsOwnRequestWhenAnotherIsPostedAfterIt(t *testing.T) {
	r := newRig(t)
	r.gh.say(session, marker.RequestText("demo-plan", head)) // comment 1: the standing request
	r.gh.script = func(poll int, g *github) {
		switch poll {
		case 2:
			g.say(session, marker.RequestText("demo-plan", head)) // comment 2: another command's request
			g.say(service, marker.NotRunFor(head, "the newer one was refused", 2))
		case 3:
			g.say(service, marker.NotRunFor(head, "ours was refused", 1))
		}
	}
	if code := r.run(); code != ask.ExitRefused || r.said("the newer one was refused") || !r.said("ours was refused") {
		t.Errorf("exit %d after %d polls: %v", code, r.gh.polls, r.lines)
	}
}
