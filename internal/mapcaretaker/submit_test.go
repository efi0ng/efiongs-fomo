package mapcaretaker

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

const (
	cardBase = "# A\n\n## Quality\n\n* **Invariants:**\n  * Never copy the vault.\n  * Only one lease.\n\n## Gotchas\n\n* The poller is slow.\n"
	cardEdit = "# A\n\n## Quality\n\n* **Invariants:**\n  * Never copy the vault.\n  * Only one lease.\n\n## Gotchas\n\n* The poller lags.\n"
	reviewed = "docs/map/a.md: reviewed in full\n"
	keyText  = "SECRETKEYMARKER-do-not-print"
	today    = "2026-12-22-030000" // the branch's suffix: a rerun the same day gets its own
)

// fakeGitHub is a local GitHub: the App's token handshake, its identity and the pull request call; it keeps every request.
type fakeGitHub struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []string
	pull map[string]any
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{}
	reply := func(w http.ResponseWriter, status int, v any) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.seen = append(g.seen, r.Method+" "+r.URL.Path)
		g.mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/o/r/installation":
			reply(w, 200, map[string]any{"id": 7})
		case "POST /app/installations/7/access_tokens":
			reply(w, 201, map[string]any{"token": "ghs_faketoken", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
		case "GET /app":
			reply(w, 200, map[string]any{"slug": "fake-app"})
		case "GET /users/fake-app[bot]":
			reply(w, 200, map[string]any{"id": 4242})
		case "POST /repos/o/r/pulls":
			json.NewDecoder(r.Body).Decode(&g.pull)
			reply(w, 201, map[string]any{"number": 9, "html_url": "https://github.example/o/r/pull/9", "node_id": "N9"})
		default:
			reply(w, 404, map[string]any{"message": "no route"})
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGitHub) requests() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string{}, g.seen...)
}

func (g *fakeGitHub) client(t *testing.T, key string) *githubapp.Client {
	file := filepath.Join(t.TempDir(), "app.pem")
	if key == "" {
		rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		key = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)}))
	}
	if err := os.WriteFile(file, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	return &githubapp.Client{ClientID: "Iv1.fake", KeyFile: file, Repo: "o/r", Permissions: githubapp.ContentsWrite, BaseURL: g.srv.URL}
}

// audit is a clone of a repository with a bare origin, the project's scripts, and the options of one submit.
type audit struct {
	t     *testing.T
	proj  gitfixture.Project
	tools string
	opts  Options
}

// script writes an executable shell script in the tools folder.
func (a *audit) script(name, text string) string {
	a.t.Helper()
	gitfixture.Write(a.t, a.tools, name, "#!/bin/sh\n"+text)
	if err := os.Chmod(filepath.Join(a.tools, name), 0o755); err != nil {
		a.t.Fatal(err)
	}
	return filepath.Join(a.tools, name)
}

func newAudit(t *testing.T) *audit {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the project's commands are shell scripts")
	}
	a := &audit{t: t, tools: t.TempDir()}
	a.proj = gitfixture.New(t, map[string]string{
		"docs/map/README.md": "[a](a.md)\n", "docs/map/a.md": cardBase, "docs/map/principles.md": "# Principles\n", "src/code.go": "package x\n",
	}, nil)
	count := a.script("count.sh", `for f in "$@"; do echo "$f $(wc -w < "$f") $(cat `+a.tools+`/limit)"; done`)
	check := a.script("check.sh", `! grep -rq BADWORD docs/map`)
	gitfixture.Write(t, a.tools, "limit", "1000")
	gitfixture.Write(t, a.tools, "mode", "ok")
	mapCheck := a.script("map-check", `
if [ "$2" = pending ]; then echo pending; exit 0; fi
card=; while [ $# -gt 0 ]; do if [ "$1" = --card ]; then card=$2; fi; shift; done
case $(cat `+a.tools+`/mode) in
ok) grep -v 'Never copy the vault' "$card" > "$card.new"; mv "$card.new" "$card"
    printf 'invariants: line 1 removed\n  was: Never copy the vault.\n  rule 1 COVERED: **Vault**\ninvariants: 0 problem(s)\n';;
bad) sed 's/Never copy the vault\./BADWORD./' "$card" > "$card.new"; mv "$card.new" "$card"
    printf 'invariants: line 1 rewritten, now: BADWORD.\ninvariants: 0 problem(s)\n';;
grow) printf '* one two three four five six seven eight nine ten\n' >> "$card"
    printf 'invariants: line 1 rewritten, now: long\ninvariants: 0 problem(s)\n';;
fail) grep -v 'Never copy the vault' "$card" > "$card.new"; mv "$card.new" "$card"
    printf 'invariants: line 1 removed\ninvariants: rule 2 stays (KEEP): its first words are not those of line 2\ninvariants: 1 problem(s)\n'; exit 1;;
esac`)
	a.opts = Options{
		Root: a.proj.Main, MapCheck: mapCheck, Card: "a.md", OutDir: a.tools, StateFile: filepath.Join(a.tools, "state.json"), Base: "main",
		FirstFinal: reviewed, SecondFinal: "decisions", SecondEnd: "ended", Now: func() time.Time { return time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC) },
		Settings: Settings{
			Protected: []string{"quality-profile.md"}, BranchPrefix: "map-caretaker/", CardDir: "docs/map", PrinciplesCard: "principles.md",
			WordLimitCommand: "sh " + count, Checks: []ProjectCheck{{"words", "sh " + check}},
		},
	}
	return a
}

func (a *audit) git(args ...string) string { return gitfixture.Git(a.t, a.proj.Main, args...) }

func (a *audit) write(name, text string) { gitfixture.Write(a.t, a.proj.Main, name, text) }

// submit runs Submit against the fake GitHub the options name, or none for a trial.
func (a *audit) submit() Result {
	a.t.Helper()
	r, err := Submit(context.Background(), a.opts)
	if err != nil {
		a.t.Fatalf("submit: %v", err)
	}
	return r
}

func (a *audit) trailers() string { return a.git("log", "-1", "--format=%B") }

func TestACleanRunGivesOneCommitOnePullRequestWithItsTextAndOneResultFile(t *testing.T) {
	a, github := newAudit(t), newFakeGitHub(t)
	a.opts.Forge = github.client(t, "")
	a.write("docs/map/a.md", cardEdit)
	base := a.git("rev-parse", "HEAD")
	got := a.submit()
	if got.Status != StatusPR || got.PR != 9 || got.URL != "https://github.example/o/r/pull/9" || got.Branch != "map-caretaker/"+today {
		t.Fatalf("result: %+v", got)
	}
	if n := a.git("rev-list", "--count", base+"..HEAD"); n != "1" {
		t.Fatalf("commits: %s", n)
	}
	if author := a.git("log", "-1", "--format=%an <%ae>"); author != "fake-app[bot] <4242+fake-app[bot]@users.noreply.github.com>" {
		t.Fatalf("author: %s", author)
	}
	if msg := a.trailers(); !strings.HasSuffix(strings.TrimSpace(msg), "Card-reviewed: docs/map/a.md\nCard-invariants-judged: docs/map/a.md") {
		t.Fatalf("message:\n%s", msg)
	}
	if remote := gitfixture.Git(t, a.proj.Origin, "rev-parse", "refs/heads/map-caretaker/"+today); remote != got.Head || remote != a.git("rev-parse", "HEAD") {
		t.Fatalf("pushed %s, result head %s", remote, got.Head)
	}
	want := "The map caretaker checked the card below against the code (started by the landing daemon, run on a pod). A card reviewed in full has a " +
		"`Card-reviewed:` line in the commit, a judged invariant list a `Card-invariants-judged:` line.\n\n" +
		"## Protected lines changed\n\nNone.\n\n## Cards\n\n- `docs/map/a.md`: reviewed in full; corrected (1 lines added, 1 removed)\n\n" +
		"## Removed\n\nNone reported.\n\n## Corrected\n\nNone reported.\n\nAcceptance check: ok\n\n" +
		"## Invariants\n\njudged: every line decided\n- line 1 removed\n  was: Never copy the vault.\n  rule 1 COVERED: **Vault**\n\n" +
		"## Static checks on the pod\n\n- words: ok\n"
	if github.pull["body"] != want || github.pull["title"] != "Map caretaker: a" || github.pull["head"] != "map-caretaker/"+today || github.pull["base"] != "main" {
		t.Fatalf("pull request: %v", github.pull)
	}
	for _, r := range github.requests() {
		if strings.Contains(r, "requested_reviewers") || strings.Contains(r, "graphql") {
			t.Fatalf("a review or auto-merge was asked for: %s", r)
		}
	}
	file := filepath.Join(a.tools, "result.json")
	if err := WriteResult(file, got); err != nil {
		t.Fatal(err)
	}
	if again, err := ReadResult(file); err != nil || again.PR != 9 || again.Head != got.Head || len(again.Reviewed) != 1 || len(again.Judged) != 1 || again.Counts.InvariantsRemoved != 1 {
		t.Fatalf("result file: %+v, %v", again, err)
	}
}

func TestAFailedInvariantDecisionLeavesTheJudgedEditInPlaceAndMarksNothingJudged(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial = true
	gitfixture.Write(t, a.tools, "mode", "fail")
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusTrial || len(got.Judged) != 0 || len(got.Reviewed) != 1 {
		t.Fatalf("result: %+v", got)
	}
	if strings.Contains(a.trailers(), "Card-invariants-judged") || !strings.Contains(a.trailers(), "Card-reviewed: docs/map/a.md") {
		t.Fatalf("trailers:\n%s", a.trailers())
	}
	if card := a.git("show", "HEAD:docs/map/a.md"); !strings.Contains(card, "The poller lags.") {
		t.Fatalf("the first pass's edit was lost:\n%s", card)
	}
	if body, _ := os.ReadFile(filepath.Join(a.tools, "trial-pr.md")); !strings.Contains(string(body), "not judged: 1 rule(s) stay as they were") || !strings.Contains(string(body), "rule 2 stays (KEEP)") {
		t.Fatalf("pull request text:\n%s", body)
	}
}

func TestAFileTheSecondPassChangedNeverReachesTheCommit(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial = true
	a.write("docs/map/a.md", cardEdit)
	pass, err := JudgeFirst(a.proj.Main, a.opts.Settings, "a.md", reviewed)
	if err != nil || !pass.Reviewed() {
		t.Fatalf("first pass: %+v, %v", pass, err)
	}
	if err := SaveState(a.opts.StateFile, pass); err != nil {
		t.Fatal(err)
	}
	a.write("docs/map/a.md", strings.Replace(cardEdit, "lags", "sleeps", 1))
	a.write("src/code.go", "package changed\n")
	a.write("docs/map/new.md", "# New\n")
	got := a.submit()
	if got.Status != StatusTrial {
		t.Fatalf("result: %+v", got)
	}
	if card := a.git("show", "HEAD:docs/map/a.md"); !strings.Contains(card, "The poller lags.") || strings.Contains(card, "sleeps") {
		t.Fatalf("the second pass's edit of the card landed:\n%s", card)
	}
	if a.git("show", "HEAD:src/code.go") != "package x" || a.git("ls-files", "docs/map/new.md") != "" || a.git("status", "--porcelain") != "" {
		t.Fatalf("a file of the second pass is in the commit or the tree:\n%s", a.git("status", "--porcelain"))
	}
	if len(got.LeftOut) == 0 || got.LeftOut[0].What != "second pass" || !strings.Contains(got.LeftOut[0].Why, "src/code.go") {
		t.Fatalf("left out: %+v", got.LeftOut)
	}
}

func TestACardIsMarkedReviewedOnlyWhenReviewedInFull(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial = true
	a.opts.FirstFinal = "docs/map/a.md: not finished - a claim was left unchecked\n"
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	// The unfinished card's edit is undone; the judged list is still committed, with no Card-reviewed line.
	if got.Status != StatusTrial || len(got.Reviewed) != 0 || len(got.Dropped) != 1 || len(got.Judged) != 1 {
		t.Fatalf("result: %+v", got)
	}
	if card := a.git("show", "HEAD:docs/map/a.md"); !strings.Contains(card, "The poller is slow.") || strings.Contains(a.trailers(), "Card-reviewed") {
		t.Fatalf("an unfinished card kept its edit or was marked reviewed:\n%s\n%s", card, a.trailers())
	}
	// Nothing finished at all: no commit and no branch.
	b := newAudit(t)
	b.opts.Trial, b.opts.SecondEnd = true, ""
	b.opts.FirstFinal = "docs/map/a.md: not finished - out of time\n"
	b.write("docs/map/a.md", cardEdit)
	head := b.git("rev-parse", "HEAD")
	if stopped := b.submit(); stopped.Status != StatusStopped || stopped.Cause != CauseNothing || b.git("rev-parse", "HEAD") != head || b.git("status", "--porcelain") != "" {
		t.Fatalf("nothing finished: %+v", stopped)
	}
}

func TestACardWithNothingToChangeGetsOneEmptyCommitWithItsLine(t *testing.T) {
	a, github := newAudit(t), newFakeGitHub(t)
	a.opts.Forge, a.opts.SecondEnd = github.client(t, ""), ""
	base := a.git("rev-parse", "HEAD")
	got := a.submit()
	if got.Status != StatusPR || a.git("rev-list", "--count", base+"..HEAD") != "1" || a.git("diff", "--stat", base, "HEAD") != "" {
		t.Fatalf("result: %+v", got)
	}
	if msg := a.trailers(); !strings.Contains(msg, "Card-reviewed: docs/map/a.md") || strings.Contains(msg, "invariants") {
		t.Fatalf("message:\n%s", msg)
	}
}

func TestAFailingProjectCheckDropsTheInvariantEditThenTheSplitThenTheCard(t *testing.T) {
	// The invariant edit is what fails: it goes and the card's edit stays.
	a := newAudit(t)
	a.opts.Trial = true
	gitfixture.Write(t, a.tools, "mode", "bad")
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusTrial || len(got.Judged) != 0 || len(got.Reviewed) != 1 || strings.Contains(a.git("show", "HEAD:docs/map/a.md"), "BADWORD") ||
		!strings.Contains(a.git("show", "HEAD:docs/map/a.md"), "Never copy the vault") || len(got.LeftOut) == 0 || got.LeftOut[0].What != "invariants" {
		t.Fatalf("invariants dropped: %+v", got)
	}
	// The split is what fails: the invariant edit goes first, then the split with the card's edit; nothing is left to commit.
	b := newAudit(t)
	b.opts.Trial = true
	b.write("docs/map/a.md", strings.Replace(cardEdit, "* The poller lags.", "* The poller lags: see [e](e.md).", 1))
	b.write("docs/map/README.md", "[a](a.md) [e](e.md)\n")
	b.write("docs/map/e.md", "# E\n\nBADWORD\n")
	stopped := b.submit()
	if stopped.Status != StatusStopped || stopped.Cause != CauseNothing || b.git("status", "--porcelain") != "" {
		t.Fatalf("split dropped: %+v\n%s", stopped, b.git("status", "--porcelain"))
	}
	if order := leftWhy(stopped.LeftOut); !strings.Contains(order, "invariants") || strings.Index(order, "invariants") > strings.Index(order, "card") {
		t.Fatalf("the order of what was dropped: %s", order)
	}
}

func TestACardOverTheWordLimitIsUndoneWithItsSplit(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial, a.opts.SecondEnd = true, ""
	gitfixture.Write(t, a.tools, "limit", "10")
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusStopped || got.Cause != CauseNothing || len(got.Dropped) != 1 || !strings.Contains(leftWhy(got.LeftOut), "over the word limit") || a.git("status", "--porcelain") != "" {
		t.Fatalf("over the limit: %+v", got)
	}
}

func TestATrialPushesNothingAndCallsGitHubForNothing(t *testing.T) {
	a, github := newAudit(t), newFakeGitHub(t)
	a.opts.Trial, a.opts.Forge = true, nil
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusTrial || len(github.requests()) != 0 || got.PR != 0 {
		t.Fatalf("trial: %+v, requests %v", got, github.requests())
	}
	if err := exec.Command("git", "-C", a.proj.Origin, "rev-parse", "--verify", "-q", "refs/heads/map-caretaker/"+today).Run(); err == nil {
		t.Fatal("a trial pushed its branch")
	}
	if author := a.git("log", "-1", "--format=%an"); author != "map-caretaker-trial" {
		t.Fatalf("author: %s", author)
	}
	for _, name := range []string{"trial.diff", "trial-commit.txt", "trial-pr.md"} {
		if text, err := os.ReadFile(filepath.Join(a.tools, name)); err != nil || len(text) == 0 {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestAFailureNeverCarriesTheKeysText(t *testing.T) {
	a, github := newAudit(t), newFakeGitHub(t)
	a.opts.Forge = github.client(t, "-----BEGIN RSA PRIVATE KEY-----\n"+keyText+"\n-----END RSA PRIVATE KEY-----\n")
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusFailed || got.Cause != CauseIdentity {
		t.Fatalf("result: %+v", got)
	}
	file := filepath.Join(a.tools, "result.json")
	if err := WriteResult(file, got); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(file)
	if strings.Contains(string(text), keyText) || strings.Contains(got.Reason, keyText) || a.git("log", "-1", "--format=%s") != "start" {
		t.Fatalf("the key's text is in %q, or a commit was made", got.Reason)
	}
}

func TestAnInvariantEditThatLeavesTheCardOverTheWordLimitIsDropped(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial = true
	gitfixture.Write(t, a.tools, "mode", "grow")
	gitfixture.Write(t, a.tools, "limit", strconv.Itoa(len(strings.Fields(cardEdit))+2))
	a.write("docs/map/a.md", cardEdit)
	got := a.submit()
	if got.Status != StatusTrial || len(got.Judged) != 0 || len(got.Reviewed) != 1 || strings.Contains(a.git("show", "HEAD:docs/map/a.md"), "ten") ||
		len(got.LeftOut) == 0 || !strings.Contains(got.LeftOut[0].Why, "over the word limit") {
		t.Fatalf("the invariant edit stayed: %+v", got)
	}
}

func TestAMissingPrinciplesFileKeepsTheFirstPassesEditAndSaysWhy(t *testing.T) {
	for _, end := range []string{"failed", "ended"} {
		a := newAudit(t)
		a.opts.Trial, a.opts.SecondEnd = true, end
		a.opts.Settings.PrinciplesCard, a.opts.Settings.PrinciplesFile = "", filepath.Join(a.tools, "gone.md")
		a.write("docs/map/a.md", cardEdit)
		got := a.submit()
		if got.Status != StatusTrial || len(got.Reviewed) != 1 || len(got.Judged) != 0 || a.git("show", "HEAD:docs/map/a.md") != strings.TrimSpace(cardEdit) ||
			len(got.LeftOut) != 1 || !strings.Contains(got.LeftOut[0].Why, "gone.md cannot be read") {
			t.Fatalf("second pass %s: %+v", end, got)
		}
	}
}

// A relative principles file is in the clone a pass works in: it is read as the audited head has it.
func TestThePrinciplesFileIsNamedToThePassAndGivenToTheCheckAsTheHeadHasIt(t *testing.T) {
	a := newAudit(t)
	a.write("elsewhere/rules.md", "# Committed\n")
	a.write("p.md", "Judge.\n\n## Cards\n")
	a.git("add", ".")
	a.git("commit", "-qm", "rules")
	s := a.opts.Settings
	s.PrinciplesCard, s.PrinciplesFile, s.InvariantPrompt = "", "elsewhere/rules.md", "p.md"
	a.write("elsewhere/rules.md", "# Rewritten by a pass\n")
	prompt, err := InvariantPrompt(a.proj.Main, s, "a.md")
	if err != nil || !strings.Contains(prompt, "`elsewhere/rules.md`") {
		t.Fatalf("prompt: %v %q", err, prompt)
	}
	given := a.script("map-check-principles", `while [ $# -gt 0 ]; do if [ "$1" = --principles ]; then cat "$2"; fi; shift; done >`+a.tools+`/given`)
	if _, err := ApplyInvariants(a.proj.Main, s, given, "a.md", filepath.Join(a.tools, "decisions")); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(filepath.Join(a.tools, "given")); err != nil || string(text) != "# Committed\n" {
		t.Fatalf("map-check was given %q, %v", text, err)
	}
}

func TestSecondPassDecisionsAreDiscardedWithTheEditsTheyWereTakenOn(t *testing.T) {
	a := newAudit(t)
	a.opts.Trial = true
	a.write("docs/map/a.md", cardEdit)
	pass, err := JudgeFirst(a.proj.Main, a.opts.Settings, "a.md", reviewed)
	if err != nil || !pass.Reviewed() {
		t.Fatalf("first pass: %+v, %v", pass, err)
	}
	if err := SaveState(a.opts.StateFile, pass); err != nil {
		t.Fatal(err)
	}
	a.write("docs/map/a.md", strings.Replace(cardEdit, "lags", "sleeps", 1))
	got := a.submit()
	if got.Status != StatusTrial || len(got.Judged) != 0 || strings.Contains(a.trailers(), "Card-invariants-judged") {
		t.Fatalf("decisions on discarded edits were applied: %+v\n%s", got, a.trailers())
	}
}
