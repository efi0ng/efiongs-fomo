package plansubmit

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const slug = "p-7-thing"

const cardV1 = `---
paths:
  - src
---
# Thing

## Quality
* **Invariants:**
  * A draft never lands.
  * A failed edit never blocks the push.
* **Evidence:** a test.
`

// stubGitHub is a local GitHub: it records each request after the token handshake and answers the routes a test sets.
type stubGitHub struct {
	mu     sync.Mutex
	routes map[string]func(w http.ResponseWriter, body map[string]any)
	log    []string
	bodies []map[string]any
	url    string
}

func newStubGitHub(t *testing.T) *stubGitHub {
	s := &stubGitHub{routes: map[string]func(http.ResponseWriter, map[string]any){}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		key := r.Method + " " + r.URL.Path
		s.mu.Lock()
		route := s.routes[key]
		if key != "GET /repos/o/r/installation" && key != "POST /app/installations/7/access_tokens" {
			s.log = append(s.log, key)
			s.bodies = append(s.bodies, body)
		}
		s.mu.Unlock()
		if route == nil {
			http.Error(w, "no route "+key, 404)
			return
		}
		route(w, body)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	s.json("GET /repos/o/r/installation", 200, map[string]any{"id": 7})
	s.json("POST /app/installations/7/access_tokens", 201, map[string]any{"token": "ghs_x", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	s.json("GET /repos/o/r/pulls", 200, []any{})
	s.json("POST /repos/o/r/pulls", 201, pr(nil))
	s.json("PATCH /repos/o/r/pulls/9", 200, map[string]any{})
	s.json("POST /repos/o/r/pulls/9/requested_reviewers", 201, map[string]any{})
	s.json("POST /graphql", 200, map[string]any{"data": map[string]any{}})
	return s
}

func (s *stubGitHub) json(key string, status int, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[key] = func(w http.ResponseWriter, _ map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
}

// openDraft has the stub hold an open draft, which the first GraphQL call (mark ready) takes out of draft.
func (s *stubGitHub) openDraft(extra map[string]any) {
	list := func(draft bool) {
		found := pr(extra)
		found["draft"] = draft
		s.json("GET /repos/o/r/pulls", 200, []any{found})
	}
	list(true)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes["POST /graphql"] = func(w http.ResponseWriter, _ map[string]any) {
		list(false)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{}})
	}
}

func pr(extra map[string]any) map[string]any {
	p := map[string]any{"number": 9, "node_id": "PR_9", "html_url": "https://example.invalid/pull/9", "body": "", "draft": false}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func (s *stubGitHub) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.log...)
}

// body is the "body" field the stub received on its request number i (counted from the first after the handshake).
func (s *stubGitHub) body(i int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	text, _ := s.bodies[i]["body"].(string)
	return text
}

// fakeApp pushes to the fixture's bare origin as plain git and sends the PR calls to the stub, which logs the push too.
type fakeApp struct {
	client *githubapp.Client
	gh     *stubGitHub
}

func (f fakeApp) Ready(ctx context.Context, branch string) (bool, error) {
	return MarkDraftReady(ctx, f.client, branch)
}

func (f fakeApp) Push(_ context.Context, checkout, branch string) (string, error) {
	f.gh.mu.Lock()
	f.gh.log, f.gh.bodies = append(f.gh.log, "push"), append(f.gh.bodies, nil)
	f.gh.mu.Unlock()
	out, err := exec.Command("git", "-C", checkout, "push", "origin", branch).CombinedOutput()
	return string(out), err
}

func (f fakeApp) Submit(ctx context.Context, in githubapp.SubmitInput) (githubapp.SubmitResult, error) {
	return f.client.Submit(ctx, in)
}

// project is a main checkout with a card, a plan worktree on wip/<slug> and a stub GitHub.
type project struct {
	gitfixture.Project
	tree   string
	gh     *stubGitHub
	out    bytes.Buffer
	errs   bytes.Buffer
	cfg    planconf.Plan
	review string
}

func newProject(t *testing.T) *project {
	t.Helper()
	p := &project{Project: gitfixture.New(t, map[string]string{"docs/map/thing.md": cardV1, "src/a.txt": "a", "tools/ci/x.toml": "x"}, nil)}
	p.tree = filepath.Join(p.Root, "worktrees", slug)
	gitfixture.Git(t, p.Main, "worktree", "add", "-b", "wip/"+slug, p.tree, "main")
	gitfixture.Git(t, p.Main, "config", "test.one", "ONE")
	gitfixture.Git(t, p.Main, "config", "test.two", "TWO")
	p.gh = newStubGitHub(t)
	p.cfg = planconf.Plan{Worktrees: "../worktrees", Base: "main", PR: planconf.PRBody{
		OpenedBy: "Opened by `plan submit`.", DraftMarker: "<!-- draft -->", CheckConfig: []string{"tools/ci/", "gate.toml"},
	}}
	return p
}

func (p *project) commit(t *testing.T, name, text string) {
	t.Helper()
	gitfixture.Write(t, p.tree, name, text)
	gitfixture.Git(t, p.tree, "add", "-A")
	gitfixture.Git(t, p.tree, "commit", "-m", "work")
}

func (p *project) submit(t *testing.T, draft bool) int {
	t.Helper()
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600)
	p.out.Reset()
	p.errs.Reset()
	return Run(context.Background(), Options{
		Main: p.Main, Plan: slug, Target: "main", ReviewFile: p.review, Draft: draft, Config: p.cfg,
		Connect: func(context.Context) (GitHub, string, error) {
			c := &githubapp.Client{ClientID: "Iv1.fake", KeyFile: keyPath, Repo: "o/r", Permissions: githubapp.ForSubmit(draft), BaseURL: p.gh.url}
			return fakeApp{c, p.gh}, "owner-x", nil
		},
		Stdout: &p.out, Stderr: &p.errs,
	})
}

func (p *project) pushed(t *testing.T) bool {
	t.Helper()
	return gitfixture.Git(t, p.Root, "ls-remote", p.Origin, "refs/heads/wip/"+slug) != ""
}

func (p *project) writeReview(t *testing.T, text string) {
	t.Helper()
	p.review = filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(p.review, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cmd(args ...string) planconf.Command { return planconf.Command{Run: args} }

func TestRefusesADirtyTreeAWrongBranchAndASlugWithNoIssue(t *testing.T) {
	p := newProject(t)
	p.cfg.Submit = []planconf.Command{cmd("git", "-C", "{worktree}", "config", "--get", "test.one")}
	gitfixture.Write(t, p.tree, "stray.txt", "x")
	if code := p.submit(t, false); code != 1 || !strings.HasPrefix(p.errs.String(), "Not made: ") || !strings.Contains(p.errs.String(), "uncommitted") {
		t.Errorf("dirty: code %d, stderr %q", code, p.errs.String())
	}
	_ = os.Remove(filepath.Join(p.tree, "stray.txt"))
	gitfixture.Git(t, p.tree, "switch", "-c", "other")
	if code := p.submit(t, false); code != 1 || !strings.Contains(p.errs.String(), "not wip/"+slug) {
		t.Errorf("branch: code %d, stderr %q", code, p.errs.String())
	}
	if p.out.Len() != 0 || len(p.gh.requests()) != 0 || p.pushed(t) {
		t.Errorf("a refusal ran a command, called GitHub or pushed: %q %v", p.out.String(), p.gh.requests())
	}
	o := Options{Main: p.Main, Plan: "nonumber", Target: "main", Config: p.cfg, Stdout: &p.out, Stderr: &p.errs}
	if code := Run(context.Background(), o); code != 1 || !strings.Contains(p.errs.String(), "the PR could not say which issue it closes") {
		t.Errorf("slug: code %d, stderr %q", code, p.errs.String())
	}
}

func TestCommandsRunInOrderWithTheirDraftFormAndSkip(t *testing.T) {
	p := newProject(t)
	gitfixture.Git(t, p.Main, "config", "test.draft", "DRAFT")
	p.cfg.Submit = []planconf.Command{
		cmd("git", "-C", "{worktree}", "config", "--get", "test.one"),
		{Run: []string{"git", "config", "--get", "test.two"}, Draft: []string{"git", "config", "--get", "test.draft"}},
		{Run: []string{"git", "config", "--get", "test.one"}, SkipOnDraft: true},
	}
	if code := p.submit(t, true); code != 0 || !strings.HasPrefix(p.out.String(), "ONE\nDRAFT\n") || strings.Count(p.out.String(), "ONE") != 1 {
		t.Fatalf("draft: code %d, stdout %q, stderr %q", code, p.out.String(), p.errs.String())
	}
	if code := p.submit(t, false); code != 0 || !strings.HasPrefix(p.out.String(), "ONE\nTWO\nONE\n") {
		t.Fatalf("final: code %d, stdout %q, stderr %q", code, p.out.String(), p.errs.String())
	}
}

func TestTheFirstFailureStopsWithItsCodeBeforeAnyPush(t *testing.T) {
	p := newProject(t)
	p.cfg.Submit = []planconf.Command{
		cmd("git", "config", "--get", "test.one"),
		cmd("git", "rev-parse", "--verify", "no-such-ref"),
		cmd("git", "config", "--get", "test.two"),
	}
	code := p.submit(t, false)
	if code != 128 || strings.Contains(p.out.String(), "TWO") || p.pushed(t) || len(p.gh.requests()) != 0 {
		t.Errorf("code %d, stdout %q, pushed %v, requests %v", code, p.out.String(), p.pushed(t), p.gh.requests())
	}
	p.cfg.Submit = []planconf.Command{cmd("git", "config", "--get", "{KEY}")}
	if code := p.submit(t, false); code != 1 || !strings.Contains(p.errs.String(), "Not made: [plan] submit[0]") {
		t.Errorf("a bad placeholder: code %d, stderr %q", code, p.errs.String())
	}
}

func TestADraftBodyHasTheMarkerAndTheFinalBodyDoesNot(t *testing.T) {
	p := newProject(t)
	p.commit(t, "tools/ci/x.toml", "changed")
	p.writeReview(t, "## Review\nAll fine. <!-- draft -->\n\n")
	if code := p.submit(t, true); code != 0 || !p.pushed(t) {
		t.Fatalf("draft: code %d, stderr %q", code, p.errs.String())
	}
	wantDraft := "Closes P-7\n\nOpened by `plan submit`.\n\n## Review\nAll fine.\n\nChanges the checks' own config: `tools/ci/x.toml`\n\n<!-- draft -->\n"
	if got := p.gh.body(2); got != wantDraft {
		t.Errorf("draft body %q", got)
	}
	if got := p.gh.requests(); strings.Join(got, ",") != "push,GET /repos/o/r/pulls,POST /repos/o/r/pulls" {
		t.Errorf("a draft asked for more: %v", got)
	}

	// The draft is open: the final submit takes it out of draft before it pushes, rewrites its body, asks for review and turns on auto-merge.
	p = newProject(t)
	p.gh.openDraft(map[string]any{"body": wantDraft})
	if code := p.submit(t, false); code != 0 {
		t.Fatalf("final: code %d, stderr %q", code, p.errs.String())
	}
	want := []string{"GET /repos/o/r/pulls", "POST /graphql", "push", "GET /repos/o/r/pulls", "PATCH /repos/o/r/pulls/9", "POST /repos/o/r/pulls/9/requested_reviewers", "POST /graphql"}
	if got := p.gh.requests(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("requests %v", got)
	}
	if got, want := p.gh.body(4), "Closes P-7\n\nOpened by `plan submit`.\n\nReview: not made\n"; got != want {
		t.Errorf("final body %q", got)
	}
}

func TestAFailedBodyEditExits3AfterThePushAndTheReviewAndHoldsAutoMerge(t *testing.T) {
	p := newProject(t)
	p.gh.json("GET /repos/o/r/pulls", 200, []any{pr(map[string]any{"body": "old\n<!-- draft -->\n"})})
	p.gh.json("PATCH /repos/o/r/pulls/9", 500, map[string]any{"message": "boom"})
	code := p.submit(t, false)
	want := "GET /repos/o/r/pulls,push,GET /repos/o/r/pulls,PATCH /repos/o/r/pulls/9,POST /repos/o/r/pulls/9/requested_reviewers"
	if code != 3 || !p.pushed(t) || strings.Join(p.gh.requests(), ",") != want {
		t.Errorf("code %d, pushed %v, requests %v", code, p.pushed(t), p.gh.requests())
	}
	if !strings.HasPrefix(p.errs.String(), "PR description not updated: ") || !strings.Contains(p.out.String(), "keeps the draft marker") {
		t.Errorf("stderr %q, stdout %q", p.errs.String(), p.out.String())
	}
}

func TestAFinalSubmitWithNothingNewWritesTheBodyBeforeReady(t *testing.T) {
	p := newProject(t)
	gitfixture.Git(t, p.tree, "push", "origin", "wip/"+slug)
	p.gh.openDraft(nil)
	if code := p.submit(t, false); code != 0 {
		t.Fatalf("code %d, stderr %q", code, p.errs.String())
	}
	want := "push,GET /repos/o/r/pulls,PATCH /repos/o/r/pulls/9,POST /graphql,POST /repos/o/r/pulls/9/requested_reviewers,POST /graphql"
	if got := strings.Join(p.gh.requests(), ","); got != want {
		t.Errorf("requests %v", got)
	}
}

func TestAFailedPushAfterReadyAsksNothingMoreAndASecondSubmitFinishes(t *testing.T) {
	p := newProject(t)
	p.gh.openDraft(nil)
	gitfixture.Git(t, p.tree, "remote", "set-url", "--push", "origin", filepath.Join(p.Root, "nowhere"))
	if code := p.submit(t, false); code != 1 || !strings.Contains(p.errs.String(), "no longer a draft") || !strings.Contains(p.errs.String(), "run submit again") {
		t.Errorf("code %d, stderr %q", code, p.errs.String())
	}
	// No review asked and no auto-merge: nothing merges the old commit by itself, approved or not.
	failed := "GET /repos/o/r/pulls,POST /graphql,push"
	if got := strings.Join(p.gh.requests(), ","); got != failed {
		t.Fatalf("requests %v", got)
	}
	gitfixture.Git(t, p.tree, "remote", "set-url", "--push", "origin", p.Origin)
	if code := p.submit(t, false); code != 0 || !p.pushed(t) {
		t.Fatalf("second submit: code %d, stderr %q", code, p.errs.String())
	}
	want := failed + ",GET /repos/o/r/pulls,push,GET /repos/o/r/pulls,PATCH /repos/o/r/pulls/9,POST /repos/o/r/pulls/9/requested_reviewers,POST /graphql"
	if got := strings.Join(p.gh.requests(), ","); got != want {
		t.Errorf("requests %v", got)
	}
}

func TestADraftThatCannotBeMadeReadyIsNotPushed(t *testing.T) {
	p := newProject(t)
	p.gh.openDraft(nil)
	p.gh.json("POST /graphql", 200, map[string]any{"errors": []any{map[string]any{"message": "boom"}}})
	if code := p.submit(t, false); code != 1 || p.pushed(t) {
		t.Errorf("ready refused: code %d, pushed %v", code, p.pushed(t))
	}

	p = newProject(t)
	p.gh.openDraft(map[string]any{"auto_merge": map[string]any{"merge_method": "merge"}})
	if code := p.submit(t, false); code != 1 || p.pushed(t) || strings.Join(p.gh.requests(), ",") != "GET /repos/o/r/pulls" {
		t.Errorf("auto-merge on: code %d, pushed %v, requests %v", code, p.pushed(t), p.gh.requests())
	}
}

func TestAFailedReadOfTheChangedPathsNeverStopsThePR(t *testing.T) {
	p := newProject(t)
	o := Options{Plan: slug, Config: p.cfg, Stdout: &p.out, Stderr: &p.errs}
	_, body := o.prText(filepath.Join(p.Root, "nowhere"), "origin/main", "P-7", "", false)
	if !strings.Contains(p.out.String(), "check-config list could not be read") || strings.Contains(body, "own config") {
		t.Errorf("stdout %q, body %q", p.out.String(), body)
	}
}

func TestAFinalSubmitMustQuoteEachInvariantTheBranchAddsOrChanges(t *testing.T) {
	p := newProject(t)
	changed := strings.Replace(cardV1, "A draft never lands.", "A draft never lands, and\n    is never marked ready.", 1)
	changed = strings.Replace(changed, "* **Evidence:**", "  * A new rule.\n* **Evidence:**", 1)
	p.commit(t, "docs/map/thing.md", changed)

	if code := p.submit(t, false); code != 1 || p.pushed(t) || len(p.gh.requests()) != 0 {
		t.Fatalf("no review file: code %d, pushed %v", code, p.pushed(t))
	}
	for _, name := range []string{"thing.md: A new rule.", "thing.md: A draft never lands, and is never marked ready."} {
		if !strings.Contains(p.errs.String(), name) {
			t.Errorf("the refusal does not name %q: %q", name, p.errs.String())
		}
	}
	if strings.Contains(p.errs.String(), "A failed edit") {
		t.Errorf("an unchanged invariant was named: %q", p.errs.String())
	}

	p.writeReview(t, "# Report\n\n## Invariants, as on the cards\n> A draft never lands, and is never\n> marked ready.\n* A new rule.\n\n## Next\n")
	if code := p.submit(t, false); code != 0 || !p.pushed(t) {
		t.Errorf("quoted: code %d, stderr %q", code, p.errs.String())
	}

	// Quoted under another heading it does not count; a draft is not checked; a branch with no invariant change needs none.
	p = newProject(t)
	p.commit(t, "docs/map/thing.md", changed)
	p.writeReview(t, "## Elsewhere\nA draft never lands, and is never marked ready.\nA new rule.\n")
	if code := p.submit(t, false); code != 1 {
		t.Errorf("a quote outside the section passed: %d", code)
	}
	if code := p.submit(t, true); code != 0 {
		t.Errorf("a draft was checked: %d, %q", code, p.errs.String())
	}
	p = newProject(t)
	p.commit(t, "src/a.txt", "b")
	if code := p.submit(t, false); code != 0 {
		t.Errorf("no invariant change: %d, %q", code, p.errs.String())
	}
}

func TestInvariantsAreComparedWithTheForkPointNotTheTargetsTip(t *testing.T) {
	p := newProject(t)
	// The target rewords an invariant after the branch forked: not the branch's change.
	reworded := strings.Replace(cardV1, "A failed edit never blocks the push.", "A failed edit never stops the push.", 1)
	gitfixture.Write(t, p.Main, "docs/map/thing.md", reworded)
	gitfixture.Git(t, p.Main, "commit", "-am", "reword on the target")
	gitfixture.Git(t, p.Main, "push", "origin", "main")
	p.commit(t, "src/a.txt", "b")
	if code := p.submit(t, false); code != 0 {
		t.Fatalf("a rewording on the target counted as the branch's: %d, %q", code, p.errs.String())
	}
	// An invariant the branch adds is still refused, and only that one.
	p = newProject(t)
	gitfixture.Write(t, p.Main, "docs/map/thing.md", reworded)
	gitfixture.Git(t, p.Main, "commit", "-am", "reword on the target")
	gitfixture.Git(t, p.Main, "push", "origin", "main")
	p.commit(t, "docs/map/thing.md", strings.Replace(cardV1, "* **Evidence:**", "  * A new rule.\n* **Evidence:**", 1))
	if code := p.submit(t, false); code != 1 || !strings.Contains(p.errs.String(), "thing.md: A new rule.") || strings.Contains(p.errs.String(), "never stops the push") || strings.Contains(p.errs.String(), "never blocks the push") {
		t.Errorf("code %d, stderr %q", code, p.errs.String())
	}
}

func TestAProjectWithNoMapNeedsNoInvariantsQuoted(t *testing.T) {
	p := newProject(t)
	gitfixture.Git(t, p.tree, "rm", "-rq", "docs")
	gitfixture.Git(t, p.tree, "commit", "-m", "no map")
	if code := p.submit(t, false); code != 0 {
		t.Errorf("code %d, stderr %q", code, p.errs.String())
	}
}

func TestIssueAndCheckConfigPrefixes(t *testing.T) {
	for slug, want := range map[string]string{"abc-12-x": "ABC-12", "fomo-9": "FOMO-9"} {
		if got, err := Issue(slug); err != nil || got != want {
			t.Errorf("%s: %q %v", slug, got, err)
		}
	}
	for _, bad := range []string{"", "x", "toolong-1-a", "Abc-1-a", "abc-x-a", "1-abc"} {
		if _, err := Issue(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	got := ChangedCheckConfig([]string{"tools/ci/a/b.toml", "tools/cix", "gate.toml", "gate.toml.bak", "src/a"}, []string{"tools/ci/", "gate.toml"})
	if strings.Join(got, ",") != "tools/ci/a/b.toml,gate.toml" {
		t.Errorf("%v", got)
	}
}

func TestTheMainCheckoutWarningComesLastAndLeavesTheExitCodeAlone(t *testing.T) {
	p := newProject(t)
	gitfixture.Write(t, p.Main, "stray.txt", "x")
	if code := p.submit(t, true); code != 0 || !strings.HasSuffix(p.errs.String(), "they may be the owner's or another session's.\n") ||
		!strings.Contains(p.errs.String(), "stray.txt") || !strings.HasSuffix(p.out.String(), "\n") {
		t.Fatalf("code %d, stderr %q", code, p.errs.String())
	}
	// A command that fails: its code and message stay, the warning follows them.
	p.cfg.Submit = []planconf.Command{cmd("git", "rev-parse", "--verify", "no-such-ref")}
	if code := p.submit(t, true); code != 128 || !strings.Contains(p.errs.String(), "Not made: git exited with 128\nwarning: the main checkout ") {
		t.Errorf("failed command: code %d, stderr %q", code, p.errs.String())
	}
	// Refused before the fetch: no warning.
	gitfixture.Write(t, p.tree, "dirty.txt", "x")
	if code := p.submit(t, true); code != 1 || strings.Contains(p.errs.String(), "warning") {
		t.Errorf("dirty tree: code %d, stderr %q", code, p.errs.String())
	}
}
