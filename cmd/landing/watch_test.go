package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

const watchBot = "acme-landing[bot]"

var (
	headA = strings.Repeat("a", 40)
	headB = strings.Repeat("b", 40)
	baseC = strings.Repeat("c", 40)
)

// fakeGitHub is a local GitHub that answers a watch: one pull request whose head, state and statuses the test sets,
// and the App's token handshake. calls counts what was asked.
type fakeGitHub struct {
	srv *httptest.Server
	mu  sync.Mutex
	// pulls is answered in turn, the last one for every call after; a status code other than 200 is the reply.
	pulls    []fakePull
	statuses map[string][]map[string]any // by commit
	asked    []string
}

type fakePull struct {
	status int
	body   string
}

func openPull(sha string) fakePull {
	return fakePull{200, fmt.Sprintf(`{"number":7,"state":"open","merged_at":null,"head":{"sha":%q}}`, sha)}
}

func botStatus(state, description, url, created string) map[string]any {
	return map[string]any{"state": state, "context": landing.StatusContext, "description": description, "target_url": url, "created_at": created, "creator": map[string]any{"login": watchBot}}
}

func newFake(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{statuses: map[string][]map[string]any{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/repos/acme/widgets/installation":
			fmt.Fprint(w, `{"id":3}`)
		case r.URL.Path == "/app/installations/3/access_tokens":
			fmt.Fprintf(w, `{"token":"ghs_faketoken","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case r.URL.Path == "/repos/acme/widgets/pulls/7":
			p := f.pulls[0]
			if len(f.pulls) > 1 {
				f.pulls = f.pulls[1:]
			}
			w.WriteHeader(p.status)
			fmt.Fprint(w, p.body)
		case strings.HasPrefix(r.URL.Path, "/repos/acme/widgets/commits/") && strings.HasSuffix(r.URL.Path, "/statuses"):
			sha := strings.Split(r.URL.Path, "/")[5]
			json.NewEncoder(w).Encode(f.statuses[sha])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGitHub) statusReads(sha string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, a := range f.asked {
		if strings.Contains(a, "/commits/"+sha+"/statuses") {
			n++
		}
	}
	return n
}

// watchRig is a project checkout the watch is run in, with the App's settings in the environment.
type watchRig struct {
	host  watchHost
	now   time.Time
	slept time.Duration
}

func newWatchRig(t *testing.T, f *fakeGitHub) *watchRig {
	// A key path is absolute on every system: on Windows "/keys/x" has no drive, so it takes the temp folder's.
	toml := strings.ReplaceAll(landingTOML, `"/keys/`, `"`+filepath.ToSlash(filepath.VolumeName(t.TempDir()))+`/keys/`)
	p := gitfixture.New(t, map[string]string{"factory.toml": toml}, nil)
	gitfixture.Git(t, p.Main, "remote", "set-url", "origin", "https://github.com/acme/widgets.git")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "app.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	r := &watchRig{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	r.host = watchHost{cwd: p.Main, home: t.TempDir(), baseURL: f.srv.URL,
		environ:  []string{"GITHUB_AGENT_CLIENT_ID=Iv1.fake", "GITHUB_AGENT_APP_KEY_FILE=" + keyFile, "GITHUB_OWNER_LOGIN=the-owner"},
		now:      func() time.Time { return r.now },
		sleep:    func(_ context.Context, d time.Duration) { r.now = r.now.Add(d); r.slept += d },
		topLevel: func(_ context.Context, cwd string) string { return cwd }}
	return r
}

func (r *watchRig) watch(args ...string) (int, string) {
	var out, errs bytes.Buffer
	code := watch(context.Background(), args, &out, &errs, r.host)
	return code, strings.TrimRight(out.String()+errs.String(), "\n")
}

const landingTOML = `[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "scope.sh"]
scope_user = "scoper"
floor_paths = ["rules/**"]
floor_tests = ["t/rules_test"]
card_paths = ["docs/map/*.md"]
deploy_key = "/keys/deploy"
deploy_key_proof = "/keys/deploy.proof"
bot_login = "acme-landing[bot]"
bot_name = "The Bot"
bot_email = "bot@example.invalid"
release_tags = "v*"
spend_key = "MAX_SPEND_USD"
spend_default = 0.67
spend_ceiling = 2.0
suite_spend = 0.5
cards = ["Card A"]

[landing.limits]
scope_seconds = 20
git_seconds = 20
clone_seconds = 20
command_seconds = 20
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 3600
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2
`

// The four exit codes, each with its one line.
func TestWatchGivesEachOfItsFourExitCodesAgainstAFakeGitHub(t *testing.T) {
	merged := fakePull{200, fmt.Sprintf(`{"number":7,"state":"closed","merged_at":"2026-12-19T09:00:00Z","merge_commit_sha":%q,"head":{"sha":%q}}`, baseC, headA)}
	closed := fakePull{200, fmt.Sprintf(`{"number":7,"state":"closed","merged_at":null,"head":{"sha":%q}}`, headA)}
	cases := []struct {
		name     string
		pulls    []fakePull
		statuses []map[string]any
		args     []string
		code     int
		line     string
	}{
		{"landed", []fakePull{merged}, nil, []string{"7"}, 0, "landed " + baseC},
		{"closed", []fakePull{closed}, nil, []string{"7"}, 1, "closed"},
		{"tests failed", []fakePull{openPull(headA)}, []map[string]any{botStatus("failure", "Tests failed", "https://example.invalid/c/1", "2026-12-19T09:50:00Z")}, []string{"7"}, 1,
			"not landed: Tests failed https://example.invalid/c/1"},
		{"tests passed, awaiting approval", []fakePull{openPull(headA)}, []map[string]any{botStatus("success", "Tests passed on "+baseC, "", "2026-12-19T09:50:00Z")}, []string{"7"}, 2, "still waiting: awaiting approval"},
		{"a snapshot before any test started", []fakePull{openPull(headA)}, nil, []string{"7", "--timeout", "0"}, 2, "still waiting: for tests to start"},
		{"a snapshot while tests run", []fakePull{openPull(headA)}, []map[string]any{botStatus("pending", "Testing on bbbbbbbb (try 1)", "", "2026-12-19T09:59:00Z")}, []string{"--timeout=0", "7"}, 2, "still waiting: tests running"},
		{"an error of the test machinery that is not retried", []fakePull{openPull(headA)}, []map[string]any{
			botStatus("error", "No counted test result", "", "2026-12-19T09:55:00Z"), botStatus("pending", "Testing", "", "2026-12-19T09:54:00Z"),
			botStatus("error", "No pod", "", "2026-12-19T09:53:00Z"), botStatus("pending", "Testing", "", "2026-12-19T09:52:00Z")}, []string{"7"}, 3, "pr_watch: STOPPED: No counted test result"},
		{"an error that is about to be retried", []fakePull{openPull(headA)}, []map[string]any{
			botStatus("error", "No pod", "", "2026-12-19T09:55:00Z"), botStatus("pending", "Testing", "", "2026-12-19T09:54:00Z")}, []string{"7", "--timeout", "0"}, 2, "still waiting: for test retry"},
		{"a missing pull request", []fakePull{{404, `{"message":"Not Found"}`}}, nil, []string{"7"}, 3, "pr_watch: STOPPED: GET /repos/acme/widgets/pulls/7: 404 {\"message\":\"Not Found\"}"},
		{"a reply that is not JSON", []fakePull{{200, "<html>"}}, nil, []string{"7"}, 3, "pr_watch: STOPPED: malformed reply (GET /repos/acme/widgets/pulls/7: the reply is not JSON)"},
	}
	for _, tc := range cases {
		f := newFake(t)
		f.pulls = tc.pulls
		f.statuses[headA] = tc.statuses
		code, line := newWatchRig(t, f).watch(tc.args...)
		if code != tc.code || line != tc.line {
			t.Errorf("%s: exit %d %q, want %d %q", tc.name, code, line, tc.code, tc.line)
		}
	}
}

// Claim 8: a push during a watch never ends it on the old head.
func TestAPushDuringAWatchNeverEndsItOnTheOldHead(t *testing.T) {
	f := newFake(t)
	// The first look sees head A, whose statuses say failed; by the time the watch confirms, the branch is at head B.
	f.pulls = []fakePull{openPull(headA), openPull(headB), openPull(headB), openPull(headB)}
	f.statuses[headA] = []map[string]any{botStatus("failure", "Tests failed", "", "2026-12-19T09:50:00Z")}
	f.statuses[headB] = []map[string]any{botStatus("success", "Tests passed on "+baseC, "", "2026-12-19T10:01:00Z")}
	code, line := newWatchRig(t, f).watch("7")
	if code != 2 || line != "still waiting: awaiting approval" {
		t.Fatalf("ended with %d %q: the result of the old head was taken", code, line)
	}
	if f.statusReads(headB) == 0 {
		t.Errorf("the new head's statuses were never read")
	}
}

func TestWatchGivesUpOnAGitHubThatKeepsFailingOnlyAfterItsGracePeriod(t *testing.T) {
	f := newFake(t)
	f.pulls = []fakePull{{502, `bad gateway`}}
	rig := newWatchRig(t, f)
	code, line := rig.watch("7")
	if code != 3 || !strings.HasPrefix(line, "pr_watch: STOPPED: GET /repos/acme/widgets/pulls/7: 502") {
		t.Fatalf("%d %q", code, line)
	}
	if rig.slept < 30*time.Minute {
		t.Errorf("gave up after %v, before the start wait and the grace were over", rig.slept)
	}
}

func TestWatchRefusesAWrongCommandLineAndMissingSettingsWithItsOwnCodes(t *testing.T) {
	f := newFake(t)
	for _, args := range [][]string{{}, {"x"}, {"0"}, {"7", "8"}, {"7", "--timeout"}, {"7", "--timeout", "soon"}, {"7", "--timeout", "-1"}} {
		if code, out := newWatchRig(t, f).watch(args...); code != landing.ExitUsage || !strings.Contains(out, "usage: landing watch") {
			t.Errorf("%v: exit %d %q", args, code, out)
		}
	}
	rig := newWatchRig(t, f)
	rig.host.environ = nil
	if code, out := rig.watch("7"); code != 3 || !strings.HasPrefix(out, "pr_watch: STOPPED: not set in the environment, .env or the files it names: GITHUB_AGENT_CLIENT_ID") {
		t.Errorf("no settings: exit %d %q", code, out)
	}
}
