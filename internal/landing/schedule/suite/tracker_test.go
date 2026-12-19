package suite

import (
	"context"
	"encoding/json"
	"io"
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
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// standIn is a Linear on 127.0.0.1 that keeps the variables of every request.
func standIn(t *testing.T) (*linear.Client, func() []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Query     string
			Variables map[string]any
		}
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		seen = append(seen, req.Variables)
		mu.Unlock()
		switch {
		case strings.Contains(req.Query, "teams("):
			io.WriteString(w, `{"data":{"teams":{"nodes":[{"id":"t1","key":"ACME","name":"Acme","states":{"nodes":[{"id":"s1","name":"Backlog","type":"backlog"}]},`+
				`"labels":{"nodes":[{"id":"l1","name":"Bug"},{"id":"l2","name":"escaped"}]}}]}}}`)
		case strings.Contains(req.Query, "issueCreate"):
			io.WriteString(w, `{"data":{"issueCreate":{"success":true,"issue":{"identifier":"ACME-9","title":"t","url":"u"}}}}`)
		case strings.Contains(req.Query, "issues(filter"):
			io.WriteString(w, `{"data":{"issues":{"nodes":[{"identifier":"ACME-3","title":"Scheduled full suite red: main at abc","description":"d","comments":{"nodes":[{"body":"run X"}]}}],`+
				`"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`)
		default:
			io.WriteString(w, `{"data":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return linear.NewClient(srv.URL, linear.StandInLogin), func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any{}, seen...) }
}

func TestTheLinearTrackerFilesWithTheProjectsSettingsAndWorksWithNoLabel(t *testing.T) {
	client, seen := standIn(t)
	ctx := context.Background()
	for _, labels := range [][]string{{"Bug", "escaped"}, nil} {
		tracker := LinearTracker{Client: client, Team: "ACME", Labels: labels, Priority: "urgent"}
		id, err := tracker.Create(ctx, "a title", "a text")
		if err != nil || id != "ACME-9" {
			t.Fatalf("%v: %q %v", labels, id, err)
		}
		input := seen()[len(seen())-1]["input"].(map[string]any)
		got, has := input["labelIds"].([]any)
		if (len(labels) == 0) == has || len(got) != len(labels) || input["priority"] != float64(1) || input["stateId"] != "s1" || input["description"] != "a text" {
			t.Errorf("labels %v: the issue asked for is %v", labels, input)
		}
	}
	open, err := LinearTracker{Client: client, Team: "ACME"}.Open(ctx)
	if err != nil || len(open) != 1 || open[0].Identifier != "ACME-3" || !strings.Contains(open[0].Text, "run X") || !strings.Contains(open[0].Text, "\nd\n") {
		t.Errorf("open issues with their comments: %+v %v", open, err)
	}
}

func TestTheLinearTrackerLetsGoOfACallThatOutlivesTheLimit(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() { close(release); srv.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := (LinearTracker{Client: linear.NewClient(srv.URL, linear.StandInLogin), Team: "ACME"}).Open(ctx); err == nil || time.Since(began) > 5*time.Second {
		t.Errorf("a call that hangs held the pass: %v after %s", err, time.Since(began))
	}
}

const projectSettings = `linear_team = "ACME"

[quality]
test_dir = "tests"
test_suffix = ".t"
code_suffixes = [".rs"]
test_definition = 'test "'
suite_output = "suite.out"
static_output = "static.out"
failed_test = '^FAIL (\S+)'
test_file = '^([^:]+)::'
error_line = '^! .*$'
static_failed = '^(\S+): failed'
causes_labels = "meta/causes.toml"
known_flaky = "tests/flaky.toml"
scope_family = "picked"
merge_titles = ['Land (?P<slug>\S+?)(?: \(run (?P<run>\S+)\))?']
`

func TestTheGitSourceFetchesTheTargetsHeadAndNamesTheLandingsUnderTheLimit(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"a.txt": "1"}, nil)
	root := t.TempDir()
	gitfixture.Write(t, root, "factory.toml", projectSettings)
	settings, err := quality.Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	start := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "checkout", "-q", "-b", "feat")
	gitfixture.Write(t, p.Main, "b.txt", "2")
	gitfixture.Git(t, p.Main, "add", "-A")
	gitfixture.Git(t, p.Main, "commit", "-m", "work")
	featHead := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "checkout", "-q", "main")
	gitfixture.Git(t, p.Main, "merge", "--no-ff", "-m", "Land acme-7-thing (run 20261218-1-aa)", "feat")
	gitfixture.Git(t, p.Main, "push", "-q", "origin", "main")
	mainHead := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")

	g := GitSource{Work: p.Main, Target: "main", Settings: settings, Git: func(ctx context.Context, dir string, args ...string) (int, string) {
		limited(t, ctx, "git")
		return landing.ExecGit(ctx, dir, args...)
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if head, err := g.Head(ctx); err != nil || head != mainHead {
		t.Errorf("the target's head: %q %v, want %q", head, err, mainHead)
	}
	merges, err := g.Merges(ctx, start, mainHead)
	if err != nil || len(merges) != 1 || merges[0] != (Merge{Plan: "acme-7-thing", RunID: "20261218-1-aa", BranchHead: featHead}) {
		t.Errorf("the landings: %+v %v", merges, err)
	}
	if _, err := (GitSource{Work: filepath.Join(root, "no-clone"), Target: "main"}).Head(ctx); err == nil || !strings.Contains(err.Error(), "not made yet") {
		t.Errorf("a clone that is not there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "no-clone")); err == nil {
		t.Errorf("the source made a clone")
	}
}

// A write that ran out of time sends nothing more: the request in flight is cancelled and none is made after, so a
// create that timed out cannot land beside its retry.
func TestALinearWriteThatRanOutOfTimeIsCancelledAndSendsNoRequest(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	inflight := make(chan struct{})
	cancelled := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		queries = append(queries, string(body))
		mu.Unlock()
		if strings.Contains(string(body), "teams(") {
			io.WriteString(w, `{"data":{"teams":{"nodes":[{"id":"t1","key":"ACME","name":"Acme","states":{"nodes":[{"id":"s1","name":"Backlog","type":"backlog"}]},"labels":{"nodes":[]}}]}}}`)
			return
		}
		close(inflight)
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-time.After(5 * time.Second):
			io.WriteString(w, `{"data":{"issueCreate":{"success":true,"issue":{"identifier":"ACME-9"}}}}`)
		}
	}))
	t.Cleanup(srv.Close)
	tracker := LinearTracker{Client: linear.NewClient(srv.URL, linear.StandInLogin), Team: "ACME"}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := tracker.Create(ctx, "t", "x"); done <- err }()
	<-inflight
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a create that ran out of time reported success")
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("the request in flight was not cancelled")
	}

	mu.Lock()
	before := len(queries)
	mu.Unlock()
	if _, err := tracker.Create(ctx, "t", "x"); err == nil {
		t.Fatal("a create with a spent context reported success")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != before {
		t.Errorf("a spent context sent %d more requests", len(queries)-before)
	}
}
