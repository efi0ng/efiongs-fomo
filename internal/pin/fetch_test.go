package pin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// fakeGitHub serves one pull request of repo "o/r" (head "h1", base "b0") and the suite's release, on 127.0.0.1 only.
type fakeGitHub struct {
	t                  *testing.T
	headSHA            string
	oldPin, newPin     []byte
	change             string
	commits            []string
	files              []map[string]string // the pull request's files; the manifest and its change file when empty
	filePages          []string            // the page query of each request for the files
	apiTokens, assetAt []string            // the Authorization header of each API request, and of each asset request
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	page := func(n int) (int, int) { // the slice of n items the requested page holds
		p, _ := strconv.Atoi(r.URL.Query().Get("page"))
		return min((p-1)*100, n), min(p*100, n)
	}
	if strings.HasPrefix(r.URL.Path, "/asset/") {
		g.assetAt = append(g.assetAt, r.Header.Get("Authorization"))
		w.Write(g.newPin)
		return
	}
	g.apiTokens = append(g.apiTokens, r.Header.Get("Authorization"))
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
		reply(map[string]any{"author": map[string]string{"login": ReleaseBot}, "assets": []map[string]any{
			{"name": "other.txt", "url": "http://" + r.Host + "/asset/other"},
			{"name": "manifest.json", "url": "http://" + r.Host + "/asset/manifest", "uploader": map[string]string{"login": ReleaseBot}}}})
	default:
		http.NotFound(w, r)
	}
}

func TestTheFetchReadsEveryPageSendsTheTokenToTheAPIOnlyAndRefusesAMovedHead(t *testing.T) {
	next := manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0")
	newBytes := raw(next)
	g := &fakeGitHub{t: t, headSHA: "h1", oldPin: raw(oldManifest), newPin: newBytes,
		change: ChangeFileFor(mustParse(raw(oldManifest)), mustParse(newBytes))}
	// 150 commits make two pages; a bad message on the second one is seen only if that page is read.
	for i := 0; i < 149; i++ {
		g.commits = append(g.commits, CommitMessage(suite, false))
	}
	g.commits = append(g.commits, "A stray commit")
	server := httptest.NewServer(g)
	defer server.Close()
	if !strings.HasPrefix(server.URL, "http://127.0.0.1:") {
		t.Fatalf("the fake server is at %s, not on 127.0.0.1", server.URL)
	}
	c := Checker{API: server.URL, Token: "secret", Client: server.Client()}

	if why := c.Check("o/r", 7, "h1"); !strings.Contains(why, "commit message is not") || !strings.Contains(why, "A stray commit") {
		t.Errorf("the second page of commits was not read: %q", why)
	}
	g.commits = g.commits[:150-1]
	g.commits = append(g.commits, CommitMessage(suite, true))
	if why := c.Check("o/r", 7, "h1"); why != "" {
		t.Errorf("a pure pin: %q", why)
	}
	for _, token := range g.apiTokens {
		if token != "Bearer secret" {
			t.Errorf("an API request sent %q", token)
		}
	}
	if len(g.assetAt) == 0 || g.assetAt[0] != "" {
		t.Errorf("the asset was fetched with %q", g.assetAt)
	}
	if why := c.Check("o/r", 7, "h0"); !strings.Contains(why, "head is h1, not the checked h0") {
		t.Errorf("a moved head: %q", why)
	}
	if why := c.Check("o/r", 8, "h1"); !strings.HasPrefix(why, "could not read the pull request: ") || !strings.Contains(why, "HTTP 404") {
		t.Errorf("an unreadable pull request must fail closed: %q", why)
	}
	g.change = "tampered"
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
	server := httptest.NewServer(g)
	defer server.Close()
	c := Checker{API: server.URL, Token: "secret", Client: server.Client()}
	if why := c.Check("o/r", 7, "h1"); why != "" {
		t.Fatalf("a pure pin: %q", why)
	}
	// 101 files make two pages. Any file beyond the two refuses the pull request, so the second page is proved by its request.
	g.filePages = nil
	for i := 0; i < 98; i++ {
		g.files = append(g.files, map[string]string{"filename": ChangeFilePath(suite), "status": "added"})
	}
	g.files = append(g.files, map[string]string{"filename": "stray.txt", "status": "added"})
	if why := c.Check("o/r", 7, "h1"); !strings.Contains(why, "the changed files are not exactly") {
		t.Errorf("a stray file was not refused: %q", why)
	}
	if strings.Join(g.filePages, ",") != "1,2" {
		t.Errorf("the pages of files read were %q, not 1 and 2", g.filePages)
	}
}
