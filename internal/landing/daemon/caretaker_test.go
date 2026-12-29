package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// caretakerHub is GitHub as a caretaker loop sees it, in memory. calls are what named a pull request.
type caretakerHub struct {
	open    []githubapp.Pull
	reviews map[int][]githubapp.Review
	events  map[int][]githubapp.Event
	calls   []string
	bodies  []string
	// onReread runs before a single pull request is read again: what happens on GitHub between the two reads.
	onReread func()
	// onReviews runs before each read of a pull request's reviews.
	onReviews func()
	// refuses is what GitHub answers every approval with; nil approves.
	refuses    error
	approveErr error
}

func (h *caretakerHub) BotLogin(context.Context) (string, error)          { return bot, nil }
func (h *caretakerHub) BranchSHA(context.Context, string) (string, error) { return sha('b'), nil }
func (h *caretakerHub) OpenPulls(context.Context) ([]githubapp.Pull, error) {
	return slices.Clone(h.open), nil
}
func (h *caretakerHub) Pull(_ context.Context, n int) (githubapp.Pull, error) {
	if h.onReread != nil {
		h.onReread()
	}
	h.calls = append(h.calls, fmt.Sprintf("pull %d", n))
	for _, p := range h.open {
		if p.Number == n {
			return p, nil
		}
	}
	return githubapp.Pull{}, errors.New("no such pull request")
}
func (h *caretakerHub) PullReviews(_ context.Context, n int) ([]githubapp.Review, error) {
	if h.onReviews != nil {
		h.onReviews()
	}
	h.calls = append(h.calls, fmt.Sprintf("reviews %d", n))
	return slices.Clone(h.reviews[n]), nil
}
func (h *caretakerHub) PullEvents(_ context.Context, n int) ([]githubapp.Event, error) {
	h.calls = append(h.calls, fmt.Sprintf("events %d", n))
	return h.events[n], nil
}
func (h *caretakerHub) EnableAutoMerge(_ context.Context, node, plan string) error {
	h.calls = append(h.calls, "auto-merge "+node+" "+plan)
	for i := range h.open {
		if h.open[i].NodeID == node {
			h.open[i].AutoMerge = &struct{}{}
		}
	}
	return nil
}
func (h *caretakerHub) Approve(_ context.Context, n int, head, body string) error {
	if err := h.approveErr; err != nil {
		h.approveErr = nil
		return err
	}
	if h.refuses != nil {
		return h.refuses
	}
	h.calls = append(h.calls, fmt.Sprintf("approve %d %s", n, head))
	h.bodies = append(h.bodies, body)
	h.review(n, bot, "APPROVED", head, t0)
	return nil
}

func (h *caretakerHub) review(n int, login, state, head string, at time.Time) {
	r := githubapp.Review{ID: int64(100 + len(h.reviews[n])), State: state, CommitID: head, SubmittedAt: at}
	r.User.Login = login
	h.reviews[n] = append(h.reviews[n], r)
}

func (h *caretakerHub) did(prefix string) int {
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// numberedRecords records only the pull requests it names.
type numberedRecords map[int]AuditRecord

func (m numberedRecords) Recorded(_ context.Context, _ time.Time, _ string, n int) (AuditRecord, Standing, error) {
	if r, ok := m[n]; ok {
		return r, AuditRecordedOK, nil
	}
	return AuditRecord{}, NotRecorded, nil
}

// caretakerRig is an entry's loop with its own pull request #11 inside every limit.
type caretakerRig struct {
	hub     *caretakerHub
	records numberedRecords
	reads   *fakeReads
	loop    *CaretakerLoop
	told    map[int]string
	now     time.Time
	said    []string
}

func caretakerPull(n int, head string) githubapp.Pull {
	var p githubapp.Pull
	p.Number, p.NodeID, p.State = n, fmt.Sprintf("node-%d", n), "open"
	p.Head.SHA, p.Head.Ref, p.Head.Repo.FullName, p.Base.Ref = head, auditBranch, repo, "main"
	p.User.Login = auditorBot
	return p
}

func newCaretakerRig() *caretakerRig {
	r := &caretakerRig{hub: &caretakerHub{open: []githubapp.Pull{caretakerPull(11, sha('a'))}, reviews: map[int][]githubapp.Review{}},
		records: numberedRecords{11: {Head: sha('a'), Card: "a.md", Run: "20261221-030000"}}, told: map[int]string{}, now: t0,
		reads: &fakeReads{commits: []githubapp.Commit{{SHA: sha('a'), Parents: []string{sha('0')}}},
			files: []githubapp.PullFile{{Name: "docs/map/a.md", Status: "modified"}}}}
	r.restart()
	return r
}

func (r *caretakerRig) restart() {
	l := NewCaretakerLoop(repo, r.hub, time.Second)
	l.Now = func() time.Time { return r.now }
	l.Say = func(s string) { r.said = append(r.said, s) }
	l.Rules = CaretakerRules{Target: "main", Owner: owner, Prefix: "wip/map-caretaker-", Limits: &AuditLanding{Records: r.records, GitHub: r.reads,
		Author: auditorBot, Target: "main", Now: func() time.Time { return r.now },
		Settings: mapcaretaker.Settings{BranchPrefix: "wip/map-caretaker-", CardDir: "docs/map", PrinciplesCard: "principles.md", Protected: []string{"quality-profile.md"}}},
		CannotLand: func(n int, _, why string) {
			if why == "" {
				delete(r.told, n)
				return
			}
			r.told[n] = why
		}}
	r.loop = l
}

func (r *caretakerRig) pass(t *testing.T) {
	t.Helper()
	if err := r.loop.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestACaretakerPullRequestThatBreaksOneLimitGetsNoApproval(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(r *caretakerRig)
		want string
	}{
		"the author is another": {func(r *caretakerRig) { r.hub.open[0].User.Login = "someone" }, "its author is someone"},
		"the first commit is not the run's": {func(r *caretakerRig) { r.records[11] = AuditRecord{Head: sha('9'), Card: "a.md"} },
			"not the audit's recorded"},
		"an update merge of the target": {func(r *caretakerRig) {
			r.reads.commits = append(r.reads.commits, githubapp.Commit{SHA: sha('c'), Parents: []string{sha('a'), sha('b')}, Tree: "the-merge"})
			r.hub.open[0].Head.SHA = sha('c')
		}, "nothing updates its branch here"},
		"a protected card": {func(r *caretakerRig) {
			r.reads.files = []githubapp.PullFile{{Name: "docs/map/quality-profile.md", Status: "modified"}}
		}, "protected card"},
		"a file outside the cards": {func(r *caretakerRig) {
			r.reads.files = append(r.reads.files, githubapp.PullFile{Name: "x.go", Status: "modified"})
		}, "which an audit may not"},
		"the owner asked for changes": {func(r *caretakerRig) { r.hub.review(11, owner, "CHANGES_REQUESTED", sha('a'), t0) }, ""},
		"no record of the run":        {func(r *caretakerRig) { delete(r.records, 11) }, ""},
		"the rules cannot be read again": {func(r *caretakerRig) {
			r.loop.Reload = func() (CaretakerRules, error) { return CaretakerRules{}, errors.New("no settings") }
		}, ""},
	} {
		r := newCaretakerRig()
		c.set(r)
		r.pass(t)
		r.pass(t)
		if r.hub.did("approve") != 0 || r.hub.did("auto-merge") != 0 {
			t.Errorf("%s: %v: the limit did not hold the approval", name, r.hub.calls)
		}
		if c.want != "" && !strings.Contains(r.told[11], c.want) || c.want == "" && r.told[11] != "" {
			t.Errorf("%s: the schedule was told %q, want %q", name, r.told[11], c.want)
		}
	}
}

func TestACaretakerApprovesItsOwnGoodPullRequestOnceAndTouchesNoOther(t *testing.T) {
	r := newCaretakerRig()
	person, elsewhere := caretakerPull(12, sha('2')), caretakerPull(13, sha('3'))
	person.Head.Ref = "wip/plan-12"
	elsewhere.Base.Ref = "other"
	r.hub.open = append(r.hub.open, person, elsewhere)
	r.records[12], r.records[13] = r.records[11], r.records[11]
	// An approval of the landing App on an older head, and anyone else's review of this one, are not "already approved".
	r.hub.review(11, bot, "APPROVED", sha('9'), t0.Add(-48*time.Hour))
	r.hub.review(11, "someone", "APPROVED", sha('a'), t0)
	// Nor is a request for changes of the App's own that was dismissed.
	r.hub.review(11, bot, "DISMISSED", sha('a'), t0)
	dismissed := githubapp.Event{Event: "review_dismissed"}
	dismissed.DismissedReview.ReviewID, dismissed.DismissedReview.State = r.hub.reviews[11][2].ID, "changes_requested"
	r.hub.events = map[int][]githubapp.Event{11: {dismissed}}
	r.pass(t)
	r.pass(t)
	if r.hub.did("auto-merge node-11 map-caretaker-2026-12-21") != 1 || r.hub.did("approve 11 "+sha('a')) != 1 || r.hub.did("approve") != 1 {
		t.Fatalf("calls %v, want auto-merge and one approval of #11's head", r.hub.calls)
	}
	if !strings.Contains(r.hub.bodies[0], "20261221-030000") {
		t.Errorf("the review does not name the run: %q", r.hub.bodies[0])
	}
	for _, call := range r.hub.calls {
		if strings.HasSuffix(call, " 12") || strings.HasSuffix(call, " 13") {
			t.Errorf("another pull request was read: %s", call)
		}
	}
}

func TestAChangeSinceTheCaretakerJudgedAPullRequestGivesNoApproval(t *testing.T) {
	for name, between := range map[string]func(r *caretakerRig){
		"a commit pushed": func(r *caretakerRig) { r.hub.open[0].Head.SHA = sha('c') },
		"retargeted":      func(r *caretakerRig) { r.hub.open[0].Base.Ref = "other" },
	} {
		r := newCaretakerRig()
		r.hub.onReread = func() { between(r); r.hub.onReread = nil }
		r.pass(t)
		if r.hub.did("approve") != 0 {
			t.Errorf("%s: approved all the same: %v", name, r.hub.calls)
		}
	}
	// The owner's reviews and the pull request are read again after auto-merge, the pull request last.
	for name, between := range map[string]func(r *caretakerRig){
		"the owner's review":                func(r *caretakerRig) { r.hub.review(11, owner, "COMMENTED", sha('a'), t0) },
		"the owner asks change":             func(r *caretakerRig) { r.hub.review(11, owner, "CHANGES_REQUESTED", sha('a'), t0) },
		"a push while the reviews are read": func(r *caretakerRig) { r.hub.open[0].Head.SHA = sha('c') },
	} {
		r := newCaretakerRig()
		reads := 0
		r.hub.onReviews = func() {
			if reads++; reads == 2 {
				between(r)
			}
		}
		r.pass(t)
		if r.hub.did("approve") != 0 {
			t.Errorf("%s: approved all the same: %v", name, r.hub.calls)
		}
	}
}

func TestARestartBetweenAutoMergeAndTheApprovalGivesOneApproval(t *testing.T) {
	r := newCaretakerRig()
	r.hub.approveErr = errCrash
	r.pass(t)
	r.restart()
	r.pass(t)
	r.restart()
	r.pass(t)
	if r.hub.did("auto-merge") != 1 || r.hub.did("approve") != 1 {
		t.Fatalf("calls %v, want auto-merge once and one approval", r.hub.calls)
	}
}

// One entry that cannot start and one that crashes leave the third entry and the landing project running.
func TestOneCaretakerEntrysFailureLeavesTheOthersRunning(t *testing.T) {
	project := newRig(t)
	project.readyToTest()
	good := newCaretakerRig()
	log := &said{}
	entries := []CaretakerEntry{{Repo: "acme/broken"}, {Repo: "acme/crashes"}, {Repo: repo}}
	sup := &Supervisor{Host: Host{Dir: t.TempDir(), Projects: []Entry{repoA}, Caretakers: entries}, Say: log.say,
		Boxes: map[string]JobService{productBoxName: newJobs()},
		Build: func(context.Context, Host, Entry) (Wiring, error) { return Wiring{Loop: project.loop}, nil },
		BuildCaretaker: func(_ context.Context, _ Host, c CaretakerEntry) (CaretakerWiring, error) {
			switch c.Repo {
			case "acme/broken":
				return CaretakerWiring{}, errors.New("no factory.toml")
			case "acme/crashes":
				panic("a fault")
			}
			return CaretakerWiring{Loop: good.loop}, nil
		}}
	if code := sup.Run(context.Background(), true); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	if len(project.jobs.started) != 1 || good.hub.did("approve") != 1 {
		t.Fatalf("the project started %v, the good entry did %v", project.jobs.started, good.hub.calls)
	}
	for _, want := range []string{"acme/broken: not running: no factory.toml", "acme/crashes: stopped, it crashed: a fault"} {
		if !log.has(want) {
			t.Errorf("not said: %q in %v", want, log.lines)
		}
	}
}

func TestACaretakerEntryOfTheDaemonFileIsCheckedAndListed(t *testing.T) {
	entry := "\n[[caretaker]]\nrepo = \"acme/cards\"\ncheckout = \"/srv/c/release\"\ndir = \"/srv/c\"\nwork = \"/srv/c/work\"\nlog_prefix = \"c\"\n" +
		"client_id = \"Iv1.fake\"\nkey_file = \"/etc/c.pem\"\nkind = \"c-cards\"\ndays = 0\n"
	body := projectToml("acme/widgets", "w")
	load := func(text string) (File, error) {
		return LoadFile(daemonFile(t, t.TempDir(), "d", "/srv/d", body+text))
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"a key left out": {"days = 0\n", "", "[[caretaker]] 1 (acme/cards): days is missing"},
		"an empty key":   {"c-cards", "", "kind is empty"},
		"a box":          {"days = 0\n", "days = 0\nbox = \"b\"\n", "unknown key caretaker.box"},
	} {
		if _, err := load(strings.Replace(entry, c.old, c.new, 1)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	shared := strings.NewReplacer("/srv/c/work", "/srv/w/work", "c-cards", "w-test", "acme/cards", "acme/widgets", "\"c\"", "\"w\"").Replace(entry)
	f, err := load(shared)
	if err != nil {
		t.Fatal(err)
	}
	refused := strings.Join(Refusals([]File{f}), "\n")
	for _, want := range []string{"project acme/widgets is listed twice", "folder " + filepath.Clean("/srv/w/work"), "job kind w-test", "log store place w"} {
		if !strings.Contains(refused, want) {
			t.Errorf("refusals lack %q: %s", want, refused)
		}
	}
	if f, err = load(entry); err != nil {
		t.Fatal(err)
	}
	r := newCaretakerRig()
	r.hub.open[0].Head.Repo.FullName = "acme/cards"
	r.loop.Repo = "acme/cards"
	var out bytes.Buffer
	checker := Checker{Out: &out, Only: "acme/cards", BuildCaretaker: func(context.Context, Host, CaretakerEntry) (CaretakerWiring, error) {
		return CaretakerWiring{Loop: r.loop, Schedules: func(context.Context) []string {
			return []string{"schedule map-caretaker (job kind c-cards): last none; off"}
		}}, nil
	}}
	code := checker.Check(context.Background(), []File{f})
	for _, want := range []string{"acme/cards (daemon d, the map caretaker only)", "open caretaker pull requests: 1", "last none; off"} {
		if code != 0 || !strings.Contains(out.String(), want) {
			t.Errorf("exit %d, the check lacks %q:\n%s", code, want, out.String())
		}
	}
	checker.BuildCaretaker = func(context.Context, Host, CaretakerEntry) (CaretakerWiring, error) {
		return CaretakerWiring{}, errors.New("no login")
	}
	if code := checker.Check(context.Background(), []File{f}); code != EntryCheckFailed {
		t.Errorf("an entry that fails its check: exit %d, want %d", code, EntryCheckFailed)
	}
	if _, err := LoadFile(daemonFile(t, t.TempDir(), "d", "/srv/d", entry)); err != nil {
		t.Errorf("a daemon of caretakers alone: %v", err)
	}
}

func TestAnApprovalGitHubKeepsRefusingIsReportedOnceSixHoursAndAnHourHavePassed(t *testing.T) {
	r := newCaretakerRig()
	r.hub.open[0].CreatedAt = t0
	r.hub.refuses = errors.New("reviews are forbidden")
	at := func(d time.Duration) string {
		r.now = t0.Add(d)
		r.pass(t)
		return r.told[11]
	}
	for _, d := range []time.Duration{0, 2 * time.Hour} {
		if got := at(d); got != "" {
			t.Fatalf("open %s: %q before it was open six hours", d, got)
		}
	}
	r.restart()
	for _, d := range []time.Duration{30 * time.Hour, 30*time.Hour + 30*time.Minute} {
		if got := at(d); got != "" {
			t.Fatalf("after a restart and a pause: %q before an hour of refusals was seen", got)
		}
	}
	got := at(31 * time.Hour)
	if !AgeReason(got) || !strings.Contains(got, "reviews are forbidden") {
		t.Fatalf("told %q, want an age reason with GitHub's own", got)
	}
	r.hub.review(11, owner, "CHANGES_REQUESTED", sha('a'), t0)
	r.hub.review(11, owner, "APPROVED", sha('a'), t0)
	if got := at(40 * time.Hour); got != "" {
		t.Fatalf("the owner asked for a change, yet told %q", got)
	}
}
