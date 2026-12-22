package pin

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeReply is a scripted failure: a status, headers and body, or a dropped connection when status is 0.
type fakeReply struct {
	status int
	header map[string]string
	body   string
}

// fakeGitHub serves one pull request of repo "o/r" (head "h1", base "b0") and the suite's release, on 127.0.0.1 only.
// The release's manifest.json redirects, as GitHub's does, to signed storage on another host name (storageHost), which
// the client of storageClient reaches on the storage server.
type fakeGitHub struct {
	mu                 sync.Mutex // the API and storage servers, and the test, share every field below
	t                  *testing.T
	headSHA            string
	oldPin, newPin     []byte
	change             string
	commits            []string
	files              []map[string]string    // the pull request's files; the manifest and its change file when empty
	filePages          []string               // the page query of each request for the files
	apiTokens, assetAt []string               // the Authorization header of each API request, and of each storage request
	fail               map[string][]fakeReply // by path: failures served, in order, before the path answers
	noManifest         bool                   // the release has no manifest.json
	requests           int
}

const storageHost = "storage.test"

// locked runs f holding the fake's lock: the test's reads and changes once the servers run.
func (g *fakeGitHub) locked(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
}

func (g *fakeGitHub) failNext(w http.ResponseWriter, r *http.Request) bool {
	replies := g.fail[r.URL.Path]
	if len(replies) == 0 {
		return false
	}
	g.fail[r.URL.Path] = replies[1:]
	f := replies[0]
	if f.status == 0 {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
		return true
	}
	for k, v := range f.header {
		w.Header().Set(k, v)
	}
	w.WriteHeader(f.status)
	w.Write([]byte(f.body))
	return true
}

// storage is the signed storage the asset redirects to.
func (g *fakeGitHub) storage() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.requests++
		g.assetAt = append(g.assetAt, r.Header.Get("Authorization"))
		if !g.failNext(w, r) {
			w.Write(g.newPin)
		}
	})
}

// start serves g and its storage; the client reaches storageHost on the storage server.
func (g *fakeGitHub) start(t *testing.T) (api string, client *http.Client) {
	server, store := httptest.NewServer(g), httptest.NewServer(g.storage())
	t.Cleanup(server.Close)
	t.Cleanup(store.Close)
	if !strings.HasPrefix(server.URL, "http://127.0.0.1:") || !strings.HasPrefix(store.URL, "http://127.0.0.1:") {
		t.Fatalf("the fake servers are at %s and %s, not on 127.0.0.1", server.URL, store.URL)
	}
	storeAddr := strings.TrimPrefix(store.URL, "http://")
	dial := (&net.Dialer{}).DialContext
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, storageHost+":") {
			addr = storeAddr
		}
		return dial(ctx, network, addr)
	}}
	return server.URL, &http.Client{Transport: transport}
}

// fakeClock records the waits; no test waits.
type fakeClock struct {
	now   time.Time
	waits []time.Duration
}

func (f *fakeClock) checker(api, token string, client *http.Client, log io.Writer) Checker {
	return Checker{API: api, Token: token, Client: client, Log: log, Now: func() time.Time { return f.now },
		Sleep: func(d time.Duration) { f.waits = append(f.waits, d); f.now = f.now.Add(d) }}
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	page := func(n int) (int, int) { // the slice of n items the requested page holds
		p, _ := strconv.Atoi(r.URL.Query().Get("page"))
		return min((p-1)*100, n), min(p*100, n)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests++
	g.apiTokens = append(g.apiTokens, r.Header.Get("Authorization"))
	if g.failNext(w, r) {
		return
	}
	if r.URL.Path == "/asset/manifest" {
		_, port, _ := net.SplitHostPort(r.Host)
		http.Redirect(w, r, "http://"+storageHost+":"+port+"/signed/manifest?sig=SIGNED-QUERY", http.StatusFound)
		return
	}
	switch p := r.URL.Path; {
	case p == "/repos/o/r/pulls/7":
		reply(map[string]any{"head": map[string]string{"sha": g.headSHA}, "base": map[string]string{"sha": "b0"}})
	case p == "/repos/o/r/pulls/7/files":
		g.filePages = append(g.filePages, r.URL.Query().Get("page"))
		files := g.files
		if files == nil {
			files = []map[string]string{{"filename": ManifestPath, "status": "modified"}, {"filename": ChangeFilePath(suite), "status": "added"}}
		}
		from, to := page(len(files))
		reply(files[from:to])
	case p == "/repos/o/r/pulls/7/commits":
		from, to := page(len(g.commits))
		var out []map[string]any
		for _, m := range g.commits[from:to] {
			out = append(out, map[string]any{"commit": map[string]string{"message": m}})
		}
		reply(out)
	case p == "/repos/o/r/contents/"+ManifestPath && r.URL.Query().Get("ref") == "b0":
		w.Write(g.oldPin)
	case p == "/repos/o/r/contents/"+ManifestPath && r.URL.Query().Get("ref") == "h1":
		w.Write(g.newPin)
	case p == "/repos/o/r/contents/"+ChangeFilePath(suite):
		w.Write([]byte(g.change))
	case p == "/repos/"+SuiteRepo+"/releases/tags/"+suite:
		assets := []map[string]any{{"name": "other.txt", "url": "http://" + r.Host + "/asset/other"}}
		if !g.noManifest {
			assets = append(assets, map[string]any{"name": "manifest.json", "url": "http://" + r.Host + "/asset/manifest", "uploader": map[string]string{"login": ReleaseBot}})
		}
		w.Header().Set("X-Ratelimit-Limit", "5000")
		w.Header().Set("X-Ratelimit-Remaining", "4990")
		w.Header().Set("X-Ratelimit-Reset", "1766419200")
		w.Header().Set("X-Ratelimit-Resource", "core")
		reply(map[string]any{"author": map[string]string{"login": ReleaseBot}, "assets": assets})
	default:
		http.NotFound(w, r)
	}
}

func TestTheFetchReadsEveryPageAndRefusesAMovedHead(t *testing.T) {
	next := manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0")
	newBytes := raw(next)
	g := &fakeGitHub{t: t, headSHA: "h1", oldPin: raw(oldManifest), newPin: newBytes,
		change: ChangeFileFor(mustParse(raw(oldManifest)), mustParse(newBytes))}
	// 150 commits make two pages; a bad message on the second one is seen only if that page is read.
	for i := 0; i < 149; i++ {
		g.commits = append(g.commits, CommitMessage(suite, false))
	}
	g.commits = append(g.commits, "A stray commit")
	api, client := g.start(t)
	c := Checker{API: api, Token: "secret", Client: client}

	if why := c.Check("o/r", 7, "h1"); !strings.Contains(why, "commit message is not") || !strings.Contains(why, "A stray commit") {
		t.Errorf("the second page of commits was not read: %q", why)
	}
	g.locked(func() { g.commits = append(g.commits[:150-1], CommitMessage(suite, true)) })
	if why := c.Check("o/r", 7, "h1"); why != "" {
		t.Errorf("a pure pin: %q", why)
	}
	if why := c.Check("o/r", 7, "h0"); !strings.Contains(why, "head is h1, not the checked h0") {
		t.Errorf("a moved head: %q", why)
	}
	if why := c.Check("o/r", 8, "h1"); !strings.HasPrefix(why, "could not read the pull request: ") || !strings.Contains(why, "HTTP 404") {
		t.Errorf("an unreadable pull request must fail closed: %q", why)
	}
	g.locked(func() { g.change = "tampered" })
	if why := c.Check("o/r", 7, "h1"); !strings.Contains(why, "change file") {
		t.Errorf("a changed change file: %q", why)
	}
}

func TestTheFetchReadsEveryPageOfFilesAndRefusesAStrayOne(t *testing.T) {
	next := manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0")
	newBytes := raw(next)
	g := &fakeGitHub{t: t, headSHA: "h1", oldPin: raw(oldManifest), newPin: newBytes,
		change:  ChangeFileFor(mustParse(raw(oldManifest)), mustParse(newBytes)),
		commits: []string{CommitMessage(suite, true)}}
	g.files = []map[string]string{{"filename": ManifestPath, "status": "modified"}, {"filename": ChangeFilePath(suite), "status": "added"}}
	api, client := g.start(t)
	c := Checker{API: api, Token: "secret", Client: client}
	if why := c.Check("o/r", 7, "h1"); why != "" {
		t.Fatalf("a pure pin: %q", why)
	}
	// 101 files make two pages. Any file beyond the two refuses the pull request, so the second page is proved by its request.
	g.locked(func() {
		g.filePages = nil
		for i := 0; i < 98; i++ {
			g.files = append(g.files, map[string]string{"filename": ChangeFilePath(suite), "status": "added"})
		}
		g.files = append(g.files, map[string]string{"filename": "stray.txt", "status": "added"})
	})
	if why := c.Check("o/r", 7, "h1"); !strings.Contains(why, "the changed files are not exactly") {
		t.Errorf("a stray file was not refused: %q", why)
	}
	g.locked(func() {
		if strings.Join(g.filePages, ",") != "1,2" {
			t.Errorf("the pages of files read were %q, not 1 and 2", g.filePages)
		}
	})
}

// purePin is a fake GitHub serving a pure pin pull request.
func purePin() *fakeGitHub {
	newBytes := raw(manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0"))
	return &fakeGitHub{headSHA: "h1", oldPin: raw(oldManifest), newPin: newBytes,
		change:  ChangeFileFor(mustParse(raw(oldManifest)), mustParse(newBytes)),
		commits: []string{CommitMessage(suite, true)}, fail: map[string][]fakeReply{}}
}

const releasePath = "/repos/" + SuiteRepo + "/releases/tags/" + suite

func TestTheTokenGoesToGitHubAndNotToTheStorageItRedirectsTo(t *testing.T) {
	g := purePin()
	api, client := g.start(t)
	var log strings.Builder
	c := (&fakeClock{}).checker(api, "secret", client, &log)
	if why := c.Check("o/r", 7, "h1"); why != "" {
		t.Fatalf("a pure pin: %q", why)
	}
	g.locked(func() {
		for _, token := range g.apiTokens {
			if token != "Bearer secret" {
				t.Errorf("a request to the API sent %q", token)
			}
		}
		if len(g.assetAt) != 1 || g.assetAt[0] != "" {
			t.Errorf("the storage on another host got %q, not one request with no token", g.assetAt)
		}
	})
	if want := "pincheck: 8 requests to GitHub; allowance 4990 of 5000 left (core, resets 1766419200)\n"; log.String() != want {
		t.Errorf("the log on success:\n%s\nwant %s", log.String(), want)
	}
	if strings.Contains(log.String(), "secret") {
		t.Errorf("the log holds the token: %s", log.String())
	}
}

func TestAReleaseNotYetFoundIsTriedAgainAfterFiveThenTenSeconds(t *testing.T) {
	g := purePin()
	g.fail[releasePath] = []fakeReply{
		{status: 404, header: map[string]string{"X-Github-Request-Id": "AB:12"}, body: `{"message":"Not Found"}`},
		{status: 502, body: "<html> bad gateway </html>"}}
	api, client := g.start(t)
	var log strings.Builder
	clock := &fakeClock{}
	if why := clock.checker(api, "secret", client, &log).Check("o/r", 7, "h1"); why != "" {
		t.Fatalf("a release found on the third try: %q\n%s", why, log.String())
	}
	if len(clock.waits) != 2 || clock.waits[0] != 5*time.Second || clock.waits[1] != 10*time.Second {
		t.Errorf("the waits were %v, not 5s then 10s", clock.waits)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 3 ||
		!strings.Contains(lines[0], "the release "+suite+" of "+SuiteRepo+" failed, try 1 of 3: HTTP 404 (Not Found); ") ||
		!strings.Contains(lines[0], "request-id=AB:12; wait 5s") ||
		!strings.Contains(lines[1], "try 2 of 3: HTTP 502 (<html> bad gateway </html>); ") || !strings.HasSuffix(lines[1], "wait 10s") ||
		!strings.Contains(lines[2], "10 requests to GitHub") {
		t.Errorf("the log:\n%s", log.String())
	}
}

func TestAReadThatKeepsFailingNamesTheRequestAndItsError(t *testing.T) {
	g := purePin()
	g.fail["/signed/manifest"] = []fakeReply{{}, {}, {}} // the connection drops three times
	api, client := g.start(t)
	var log strings.Builder
	clock := &fakeClock{}
	why := clock.checker(api, "secret", client, &log).Check("o/r", 7, "h1")
	if !strings.HasPrefix(why, "could not read the manifest.json of release "+suite+": network error: ") || !strings.HasSuffix(why, " (after 3 tries)") {
		t.Errorf("the reason: %q", why)
	}
	if len(clock.waits) != 2 {
		t.Errorf("the waits were %v, not two", clock.waits)
	}
	if out := why + log.String(); strings.Contains(out, "SIGNED-QUERY") || strings.Contains(out, "secret") {
		t.Errorf("the reason or log holds the signed query or the token:\n%s\n%s", why, log.String())
	}
	if !strings.Contains(log.String(), "try 3 of 3") || !strings.Contains(log.String(), "wait none, stopping") {
		t.Errorf("the log:\n%s", log.String())
	}
}

func TestOnlyAReleaseThatWasReadAndHasNoneHasNoPublishedManifest(t *testing.T) {
	g := purePin()
	g.noManifest = true
	api, client := g.start(t)
	clock := &fakeClock{}
	if why := clock.checker(api, "secret", client, nil).Check("o/r", 7, "h1"); why != "suite "+suite+" has no published manifest.json" {
		t.Errorf("the reason: %q", why)
	}
	if len(clock.waits) != 0 {
		t.Errorf("waited %v", clock.waits)
	}
}

func TestAnyOtherRefusalStopsAtOnce(t *testing.T) {
	g := purePin()
	g.fail[releasePath] = []fakeReply{{status: 401, body: `{"message":"Bad credentials"}`}}
	api, client := g.start(t)
	clock := &fakeClock{}
	why := clock.checker(api, "secret", client, nil).Check("o/r", 7, "h1")
	if why != "could not read the release "+suite+" of "+SuiteRepo+": HTTP 401 (Bad credentials)" || len(clock.waits) != 0 {
		t.Errorf("the reason %q after waits %v", why, clock.waits)
	}
	// A pull request not found is not just published: no repeat.
	if why := clock.checker(api, "secret", client, nil).Check("o/r", 8, "h1"); why != "could not read the pull request: HTTP 404 (404 page not found)" || len(clock.waits) != 0 {
		t.Errorf("a missing pull request: %q after waits %v", why, clock.waits)
	}
}

func TestARateLimitWaitsAsGitHubSaysAndStopsPastTwoMinutes(t *testing.T) {
	start := time.Date(2026, 12, 22, 15, 35, 0, 0, time.UTC)
	reset := func(d time.Duration) string { return strconv.FormatInt(start.Add(d).Unix(), 10) }
	for _, c := range []struct {
		name    string
		reply   fakeReply
		waits   []time.Duration
		why     string
		replies int
	}{
		{"429 with Retry-After", fakeReply{status: 429, header: map[string]string{"Retry-After": "30"}}, []time.Duration{30 * time.Second}, "", 1},
		{"Retry-After below the gap", fakeReply{status: 429, header: map[string]string{"Retry-After": "1"}}, []time.Duration{5 * time.Second}, "", 1},
		{"403 with no allowance left", fakeReply{status: 403, header: map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": reset(90 * time.Second)},
			body: `{"message":"API rate limit exceeded"}`}, []time.Duration{90 * time.Second}, "", 1},
		{"a secondary limit", fakeReply{status: 403, body: `{"message":"You have exceeded a secondary rate limit."}`}, []time.Duration{60 * time.Second}, "", 1},
		{"a reset past two minutes", fakeReply{status: 403, header: map[string]string{"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": reset(40 * time.Minute)},
			body: `{"message":"API rate limit exceeded"}`}, nil,
			"could not read the release " + suite + " of " + SuiteRepo + ": HTTP 403 (API rate limit exceeded); rate limited until 2026-12-22T16:15:00Z", 0},
		{"a plain 403 is a refusal", fakeReply{status: 403, body: `{"message":"Resource not accessible by integration"}`}, nil,
			"could not read the release " + suite + " of " + SuiteRepo + ": HTTP 403 (Resource not accessible by integration)", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := purePin()
			g.fail[releasePath] = []fakeReply{c.reply}
			api, client := g.start(t)
			clock := &fakeClock{now: start}
			var log strings.Builder
			why := clock.checker(api, "secret", client, &log).Check("o/r", 7, "h1")
			if why != c.why || len(clock.waits) != len(c.waits) || (len(c.waits) > 0 && clock.waits[0] != c.waits[0]) {
				t.Errorf("reason %q, waits %v; want %q, %v\n%s", why, clock.waits, c.why, c.waits, log.String())
			}
			// The pull request, its files and commits, the two manifests and the change file, then one release read only.
			g.locked(func() {
				if c.why != "" && g.requests != 7 {
					t.Errorf("%d requests after a stop", g.requests)
				}
			})
		})
	}
}
