package githubapp

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

var ctx = context.Background()

func TestJWTIsSignedInGoAndVerifies(t *testing.T) {
	for _, pkcs8 := range []bool{false, true} {
		keyFile, pub := writeKey(t, pkcs8)
		now := time.Unix(1_800_000_000, 0)
		jwt, err := AppJWT("Iv1.fake", keyFile, now)
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(jwt, ".")
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
			t.Fatalf("pkcs8=%v: signature does not verify: %v", pkcs8, err)
		}
		var head, claims map[string]any
		h, _ := base64.RawURLEncoding.DecodeString(parts[0])
		c, _ := base64.RawURLEncoding.DecodeString(parts[1])
		json.Unmarshal(h, &head)
		json.Unmarshal(c, &claims)
		if head["alg"] != "RS256" || claims["iss"] != "Iv1.fake" || claims["iat"] != float64(now.Unix()-60) || claims["exp"] != float64(now.Unix()+540) {
			t.Errorf("head %v claims %v", head, claims)
		}
	}
}

func TestTokenAsksOnlyThePermissionsOfItsUse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		perms Permissions
		want  map[string]any
	}{
		{"draft submit", ForSubmit(true), map[string]any{"pull_requests": "write", "issues": "write", "contents": "read", "metadata": "read"}},
		{"final submit", ForSubmit(false), map[string]any{"pull_requests": "write", "issues": "write", "contents": "write", "metadata": "read"}},
		{"named repo", PushNamed, map[string]any{"contents": "write"}},
	} {
		s := newStub(t)
		token, err := s.client(t, tc.perms).Token(ctx)
		if err != nil || token != stubToken {
			t.Fatalf("%s: %q %v", tc.name, token, err)
		}
		grant := s.log[1]
		if grant.Method != "POST" || grant.Target != "/app/installations/7/access_tokens" ||
			!reflect.DeepEqual(grant.Body["permissions"], tc.want) || !reflect.DeepEqual(grant.Body["repositories"], []any{"r"}) {
			t.Errorf("%s: grant %+v", tc.name, grant)
		}
		if !strings.HasPrefix(grant.Auth, "Bearer ey") || s.log[0].Auth != grant.Auth {
			t.Errorf("%s: the App's JWT is the bearer of both handshake calls", tc.name)
		}
	}
}

func TestTokenIsKeptUntilAMinuteBeforeItExpires(t *testing.T) {
	s := newStub(t)
	c := s.client(t, ReadWrite)
	now := time.Now()
	c.Now = func() time.Time { return now }
	c.Token(ctx)
	c.Token(ctx)
	if s.count() != 2 {
		t.Fatalf("a held token asked again: %d requests", s.count())
	}
	now = now.Add(61 * time.Minute)
	c.Token(ctx)
	if s.count() != 4 {
		t.Errorf("an expired token was not minted again: %d requests", s.count())
	}
}

func TestTokenIsRefusedForAMovedRepositoryAndAnEmptyReply(t *testing.T) {
	moved := newStub(t)
	moved.route("GET /repos/old/r/installation", func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Location", "/repos/o/r/installation")
		w.WriteHeader(http.StatusMovedPermanently)
	})
	empty := newStub(t)
	empty.json("POST /app/installations/7/access_tokens", 201, map[string]any{})
	for _, tc := range []struct {
		s          *stub
		repo, want string
		requests   int // the stub's log: the handshake alone, the redirect never followed
	}{{moved, "old/r", "old/r has moved", 1}, {empty, "o/r", "holds no token", 2}} {
		keyFile, _ := writeKey(t, false)
		c := &Client{ClientID: "Iv1.fake", KeyFile: keyFile, Repo: tc.repo, Permissions: ReadWrite, BaseURL: tc.s.srv.URL}
		token, err := c.Token(ctx)
		if token != "" || err == nil || !strings.Contains(err.Error(), tc.want) || len(tc.s.log) != tc.requests {
			t.Errorf("%s: token %q, error %v, requests %v", tc.repo, token, err, tc.s.log)
		}
	}
}

func TestCredentialTarget(t *testing.T) {
	for _, tc := range []struct {
		request, named string
		repo           string
		perms          Permissions
		ok             bool
	}{
		{"protocol=https\nhost=github.com\n", "", "o/r", PushOwn, true},
		{"path=o/r.git\n", "", "o/r", PushOwn, true},
		{"path=O/R.git\n", "", "O/R", PushOwn, true},
		{"path=o/other.git\n", "", "o/other", PushNamed, true},
		{"path=o/other\n", "p/pages", "p/pages", PushNamed, true},
		{"", "o/r", "o/r", PushNamed, true}, // --repo wins, even over the checkout's own
		{"path=../etc\n", "", "", nil, false},
		{"path=\n", "", "", nil, false},
		{"path=a/b/c\n", "", "", nil, false},
	} {
		repo, perms, ok := CredentialTarget(tc.request, tc.named, "o/r")
		if repo != tc.repo || !reflect.DeepEqual(perms, tc.perms) || ok != tc.ok {
			t.Errorf("%q --repo %q: %q %v %v", tc.request, tc.named, repo, perms, ok)
		}
	}
}

func TestCredentialAnswersOnlyHttpsGithub(t *testing.T) {
	s := newStub(t)
	c := s.client(t, PushOwn)
	for _, request := range []string{"protocol=https\nhost=evil.example\n", "protocol=http\nhost=github.com\n", "host=github.com\n", "protocol=https\nhost=github.com.evil.example\n"} {
		got, err := CredentialAnswer(ctx, c, request)
		if got != "" || err != nil {
			t.Errorf("%q: %q %v", request, got, err)
		}
	}
	if s.count() != 0 {
		t.Fatalf("a token was minted for another host: %d requests", s.count())
	}
	got, err := CredentialAnswer(ctx, c, "protocol=https\nhost=github.com\npath=o/r.git\n")
	if want := "username=x-access-token\npassword=" + stubToken + "\n"; got != want || err != nil {
		t.Errorf("answer %q %v", got, err)
	}
	if !reflect.DeepEqual(s.log[1].Body["permissions"].(map[string]any)["workflows"], "write") {
		t.Errorf("the own repository's push token lacks workflows write: %v", s.log[1].Body)
	}
}

func TestSecretsNeverReachAnError(t *testing.T) {
	keyFile, _ := writeKey(t, false)
	secret := "-----BEGIN-SECRET-LINE-----"
	bad := filepath.Join(t.TempDir(), "bad.pem")
	os.WriteFile(bad, []byte(secret), 0o600)
	_, err := AppJWT("id", bad, time.Now())
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("a bad key file: %v", err)
	}
	s := newStub(t)
	// GitHub echoing the installation token back in a refusal must not carry it into the message.
	s.route("GET /repos/o/r/pulls/5", func(w http.ResponseWriter, _ map[string]any) {
		http.Error(w, "denied for "+stubToken, http.StatusForbidden)
	})
	c := &Client{ClientID: "id", KeyFile: keyFile, Repo: "o/r", Permissions: ReadWrite, BaseURL: s.srv.URL}
	err = c.call(ctx, "GET", "/repos/o/r/pulls/5", nil, nil)
	var api *APIError
	if err == nil || strings.Contains(err.Error(), stubToken) || !strings.Contains(err.Error(), "403") || !errorsAs(err, &api) || api.Status != 403 {
		t.Errorf("error %v", err)
	}
}

func errorsAs(err error, target **APIError) bool {
	a, ok := err.(*APIError)
	*target = a
	return ok
}

func TestPushAsTheAppKeepsTheTokenOffTheCommandLine(t *testing.T) {
	s := newStub(t)
	c := s.client(t, PushOwn)
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	bare := filepath.Join(dir, "remote.git")
	run("init", "--bare", "-b", "main", bare)
	work := filepath.Join(dir, "work")
	run("init", "-b", "wip/x", work)
	run("-C", work, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "one")
	run("-C", work, "remote", "add", "origin", bare)
	out, err := c.Push(ctx, work, "wip/x")
	if err != nil || strings.Contains(out, stubToken) {
		t.Fatalf("push: %q %v", out, err)
	}
	heads, _ := exec.Command("git", "-C", bare, "branch", "--list").Output()
	if !strings.Contains(string(heads), "wip/x") {
		t.Errorf("the branch did not arrive: %q", heads)
	}
}

func TestLoadSettingsByPointerAndRefuseByName(t *testing.T) {
	dir := t.TempDir()
	secrets, settings := filepath.Join(dir, "secrets.env"), filepath.Join(dir, "settings.env")
	os.WriteFile(secrets, []byte("GITHUB_AGENT_CLIENT_ID=Iv1.fake\nGITHUB_AGENT_APP_KEY_FILE=/k/app.pem\n"), 0o600)
	os.WriteFile(settings, []byte("GITHUB_OWNER_LOGIN=owner-x\n"), 0o600)
	checkout := filepath.Join(dir, "co")
	os.Mkdir(checkout, 0o755)
	os.WriteFile(filepath.Join(checkout, ".env"), []byte("SECRETS_FILES="+secrets+"\nSETTINGS_FILE="+settings+"\n"), 0o600)
	got, err := LoadSettings(checkout, nil, dir)
	if want := (Settings{"Iv1.fake", "/k/app.pem", "owner-x"}); got != want || err != nil {
		t.Fatalf("%+v %v", got, err)
	}
	got, _ = LoadSettings(checkout, []string{"GITHUB_OWNER_LOGIN=from-env"}, dir)
	if got.OwnerLogin != "from-env" {
		t.Errorf("the environment does not win: %+v", got)
	}
	os.WriteFile(secrets, []byte("GITHUB_AGENT_CLIENT_ID=super-secret-id\n"), 0o600)
	os.WriteFile(settings, nil, 0o600)
	_, err = LoadSettings(checkout, nil, dir)
	if err == nil || !strings.Contains(err.Error(), "GITHUB_AGENT_APP_KEY_FILE, GITHUB_OWNER_LOGIN") || strings.Contains(err.Error(), "super-secret-id") {
		t.Errorf("refusal %v", err)
	}
}

func TestRepoFromOriginAndHelperCommand(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/o/r.git": "o/r", "https://github.com/o/r": "o/r", "git@github.com:o/r.git": "o/r",
		"ssh://git@github.com/o/r.git": "o/r", "https://x-access-token:abc@github.com/o/r.git": "o/r",
	} {
		if got, err := RepoFromRemote(url); got != want || err != nil {
			t.Errorf("%s: %q %v", url, got, err)
		}
	}
	if _, err := RepoFromRemote("https://example.com/o/r.git"); err == nil {
		t.Error("another host accepted")
	}
	if got := HelperCommand("/co/.fomo-bin/fomo", "/co"); got != `!"/co/.fomo-bin/fomo" plan credential --settings-from "/co"` {
		t.Errorf("helper %q", got)
	}
}

const (
	lookup   = "GET /repos/o/r/pulls?state=open&head=o:wip/p-1-x"
	graphql  = "POST /graphql"
	review   = "POST /repos/o/r/pulls/9/requested_reviewers"
	editBody = "PATCH /repos/o/r/pulls/9"
)

func target(r seen) string { return r.Method + " " + r.Target }

func targets(s *stub) []string {
	var out []string
	for _, r := range s.requests() {
		out = append(out, target(r))
	}
	return out
}

func input() SubmitInput {
	return SubmitInput{Plan: "p-1-x", Base: "main", Title: "Land p-1-x (P-1)", Body: "Closes P-1", Owner: "owner-x", DraftMarker: "<!-- draft -->"}
}

func prReply(extra map[string]any) map[string]any {
	pr := map[string]any{"number": 9, "node_id": "PR_node", "html_url": "https://github.com/o/r/pull/9", "body": "old", "draft": false}
	for k, v := range extra {
		pr[k] = v
	}
	return pr
}

// routePRs answers the PR lookup with found (nil: none) and every write with success.
func routePRs(s *stub, found map[string]any) {
	s.route("GET /repos/o/r/pulls", func(w http.ResponseWriter, _ map[string]any) {
		if found == nil {
			w.Write([]byte("[]"))
			return
		}
		json.NewEncoder(w).Encode([]any{found})
	})
	s.route("POST /repos/o/r/pulls", func(w http.ResponseWriter, _ map[string]any) { json.NewEncoder(w).Encode(prReply(nil)) })
	s.json(review, 201, map[string]any{})
	s.json("PATCH /repos/o/r/pulls/9", 200, map[string]any{})
	s.json(graphql, 200, map[string]any{"data": map[string]any{}})
}

func TestSubmitOpensThenAsksReviewThenAutoMerge(t *testing.T) {
	s := newStub(t)
	routePRs(s, nil)
	got, err := s.client(t, ContentsWrite).Submit(ctx, input())
	if err != nil || got.BodyErr != nil || !strings.Contains(got.Message, "opened PR #9 for wip/p-1-x into main") || !strings.Contains(got.Message, "review requested from owner-x") {
		t.Fatalf("%+v %v", got, err)
	}
	want := []string{lookup, "POST /repos/o/r/pulls", review, graphql}
	if !reflect.DeepEqual(targets(s), want) {
		t.Fatalf("requests %v want %v", targets(s), want)
	}
	rs := s.requests()
	if !reflect.DeepEqual(rs[1].Body, map[string]any{"head": "wip/p-1-x", "base": "main", "title": "Land p-1-x (P-1)", "body": "Closes P-1"}) {
		t.Errorf("open body %v", rs[1].Body)
	}
	if !reflect.DeepEqual(rs[2].Body, map[string]any{"reviewers": []any{"owner-x"}}) {
		t.Errorf("review body %v", rs[2].Body)
	}
	vars := rs[3].Body["variables"].(map[string]any)
	if vars["id"] != "PR_node" || vars["title"] != "Land p-1-x" || !strings.Contains(rs[3].Body["query"].(string), "enablePullRequestAutoMerge(input: {pullRequestId: $id, mergeMethod: MERGE, commitHeadline: $title})") {
		t.Errorf("auto-merge %v", rs[3].Body)
	}
}

func TestSubmitDraftOpensADraftAndAsksNothing(t *testing.T) {
	s := newStub(t)
	routePRs(s, nil)
	in := input()
	in.Draft = true
	got, err := s.client(t, ReadWrite).Submit(ctx, in)
	if err != nil || !strings.Contains(got.Message, "a draft") || !strings.Contains(got.Message, "no review requested") {
		t.Fatalf("%+v %v", got, err)
	}
	if want := []string{lookup, "POST /repos/o/r/pulls"}; !reflect.DeepEqual(targets(s), want) {
		t.Errorf("requests %v", targets(s))
	}
	if s.requests()[1].Body["draft"] != true {
		t.Errorf("not opened as a draft: %v", s.requests()[1].Body)
	}
}

func TestSubmitTakesAnOpenDraftOutOfDraftAndRewritesItsBody(t *testing.T) {
	s := newStub(t)
	routePRs(s, prReply(map[string]any{"draft": true}))
	got, err := s.client(t, ContentsWrite).Submit(ctx, input())
	if err != nil || got.BodyErr != nil || !strings.Contains(got.Message, "the push updated it") {
		t.Fatalf("%+v %v", got, err)
	}
	want := []string{lookup, editBody, graphql, review, graphql}
	if !reflect.DeepEqual(targets(s), want) {
		t.Fatalf("requests %v want %v", targets(s), want)
	}
	rs := s.requests()
	if !reflect.DeepEqual(rs[1].Body, map[string]any{"body": "Closes P-1"}) || !strings.Contains(rs[2].Body["query"].(string), "markPullRequestReadyForReview") {
		t.Errorf("edit %v ready %v", rs[1].Body, rs[2].Body)
	}
}

func TestAutoMergeRefusalDoesNotUndoTheReviewRequest(t *testing.T) {
	s := newStub(t)
	routePRs(s, nil)
	s.json(graphql, 200, map[string]any{"errors": []any{map[string]any{"message": "Pull request is in clean status"}}})
	got, err := s.client(t, ContentsWrite).Submit(ctx, input())
	if err != nil || got.BodyErr != nil {
		t.Fatalf("a refused auto-merge became a failure: %+v %v", got, err)
	}
	if !strings.Contains(got.Message, "review requested from owner-x") || !strings.Contains(got.Message, "PR #9: auto-merge was not enabled: Pull request is in clean status") {
		t.Errorf("message %q", got.Message)
	}
	if !reflect.DeepEqual(targets(s), []string{lookup, "POST /repos/o/r/pulls", review, graphql}) {
		t.Errorf("requests %v", targets(s))
	}
}

func TestFailedBodyEditIsReportedAndStopsNothing(t *testing.T) {
	s := newStub(t)
	routePRs(s, prReply(map[string]any{"body": "x <!-- draft -->"}))
	s.json(editBody, 500, map[string]any{"message": "boom"})
	got, err := s.client(t, ContentsWrite).Submit(ctx, input())
	if err != nil || got.BodyErr == nil || !strings.Contains(got.BodyErr.Error(), "PATCH /repos/o/r/pulls/9: 500") {
		t.Fatalf("%+v %v", got, err)
	}
	// The old body keeps the draft marker: the review is asked, auto-merge is not.
	if want := []string{lookup, editBody, review}; !reflect.DeepEqual(targets(s), want) {
		t.Errorf("requests %v want %v", targets(s), want)
	}
	if !strings.Contains(got.Message, "keeps the draft marker") {
		t.Errorf("message %q", got.Message)
	}
}

// Claim 2: listing a PR's comments reads every page; a comment is posted with the installation token.
func TestListCommentsReadsEveryPageAndPostCommentPosts(t *testing.T) {
	s := newStub(t)
	full := make([]map[string]any, perPage)
	for i := range full {
		full[i] = map[string]any{"body": "filler", "user": map[string]any{"login": "someone"}}
	}
	reads := 0
	s.route("GET /repos/o/r/issues/5/comments", func(w http.ResponseWriter, _ map[string]any) {
		reads++
		if reads == 1 {
			json.NewEncoder(w).Encode(full)
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"id": 4242, "body": "last", "user": map[string]any{"login": "the-app[bot]"}}})
	})
	s.json("POST /repos/o/r/issues/5/comments", 201, map[string]any{})
	c := s.client(t, ReadWrite)
	got, err := c.ListComments(context.Background(), 5)
	if err != nil || len(got) != perPage+1 || got[perPage] != (Comment{ID: 4242, Login: "the-app[bot]", Body: "last"}) {
		t.Fatalf("got %d comments, %v", len(got), err)
	}
	if err := c.PostComment(context.Background(), 5, "hello"); err != nil {
		t.Fatal(err)
	}
	reqs := s.requests()
	last := reqs[len(reqs)-1]
	if last.Method != "POST" || last.Body["body"] != "hello" || last.Auth != "Bearer "+stubToken {
		t.Errorf("the post was %+v", last)
	}
}

// Marking a draft ready makes GitHub ask the code owners itself, and it then refuses the App's own request (422). The
// owner is asked all the same, so submit goes on to auto-merge; a refusal with the owner not asked stays a failure.
func TestARefusedReviewRequestForAnOwnerAlreadyAskedIsNoFailure(t *testing.T) {
	for _, asked := range []bool{true, false} {
		s := newStub(t)
		routePRs(s, prReply(map[string]any{"draft": true}))
		s.json(review, 422, map[string]any{"message": "Validation Failed", "errors": []any{"Could not add requested reviewers to pull request."}})
		requested := []any{}
		if asked {
			requested = append(requested, map[string]any{"login": "Owner-X"})
		}
		s.json("GET /repos/o/r/pulls/9", 200, map[string]any{"requested_reviewers": requested})
		got, err := s.client(t, ContentsWrite).Submit(ctx, input())
		if asked {
			if err != nil {
				t.Fatalf("owner already asked: %v", err)
			}
			want := []string{lookup, editBody, graphql, review, "GET /repos/o/r/pulls/9", graphql}
			if !reflect.DeepEqual(targets(s), want) {
				t.Errorf("requests %v want %v", targets(s), want)
			}
		} else if err == nil {
			t.Errorf("owner not asked, yet no failure: %+v", got)
		}
	}
}

// A status read only reads: its token asks statuses read, every page is read, and each status keeps who posted it.
func TestStatusesReadEveryPageWithTheirCreatorsAndAskOnlyReadPermission(t *testing.T) {
	s := newStub(t)
	full := make([]map[string]any, perPage)
	for i := range full {
		full[i] = map[string]any{"state": "error", "context": "x", "creator": map[string]any{"login": "someone"}}
	}
	reads := 0
	s.route("GET /repos/o/r/commits/abc/statuses", func(w http.ResponseWriter, _ map[string]any) {
		reads++
		if reads == 1 {
			json.NewEncoder(w).Encode(full)
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"state": "success", "context": "landing/tests", "description": "Tests passed on 1", "target_url": "u", "creator": map[string]any{"login": "the-app[bot]"}}})
	})
	got, err := s.client(t, StatusRead).Statuses(ctx, "abc")
	want := Status{State: "success", Context: "landing/tests", Description: "Tests passed on 1", TargetURL: "u", Creator: "the-app[bot]"}
	if err != nil || len(got) != perPage+1 || got[perPage] != want || got[0].Creator != "someone" {
		t.Fatalf("got %d statuses, last %+v, %v", len(got), got[len(got)-1], err)
	}
	if grant := s.log[1].Body["permissions"]; !reflect.DeepEqual(grant, map[string]any{"statuses": "read", "metadata": "read"}) {
		t.Errorf("the token asked %v", grant)
	}
	for _, r := range s.requests() {
		if r.Method != "GET" {
			t.Errorf("a status read sent %s %s", r.Method, r.Target)
		}
	}
}

// The text of a refusal is cut at 300 characters, not 300 bytes: the update's comment quotes it, and a cut inside a
// letter is a broken one.
func TestARefusalsTextIsCutAtCharactersNotBytes(t *testing.T) {
	keyFile, _ := writeKey(t, false)
	s := newStub(t)
	s.route("PUT /repos/o/r/pulls/5/update-branch", func(w http.ResponseWriter, _ map[string]any) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(strings.Repeat("é", 400)))
	})
	c := &Client{ClientID: "id", KeyFile: keyFile, Repo: "o/r", Permissions: ReadWrite, BaseURL: s.srv.URL}
	err := c.UpdateBranch(ctx, 5, "h")
	want := "PUT /repos/o/r/pulls/5/update-branch: 409 " + strings.Repeat("é", 300)
	if err == nil || err.Error() != want {
		t.Errorf("the refusal reads %q, want %q", err, want)
	}
}

// The App's keys are found in the Factory's secrets folder with no pointer anywhere.
func TestLoadSettingsFindsTheFactorysSecretsFolderAlone(t *testing.T) {
	dir := t.TempDir()
	folder, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, nil), Home: func() (string, error) { return dir, nil }}.Secrets()
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "secrets.env"), []byte("GITHUB_AGENT_CLIENT_ID=Iv1.fake\nGITHUB_AGENT_APP_KEY_FILE=/k/app.pem\nGITHUB_OWNER_LOGIN=owner-x\n"), 0o600)
	got, err := LoadSettings(t.TempDir(), nil, dir)
	if want := (Settings{"Iv1.fake", "/k/app.pem", "owner-x"}); got != want || err != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

// Where the identity's own files name a client id, no other layer may put another App in its place, also when only the
// checkout's .env names the identity. Files that name none refuse nothing.
func TestLoadSettingsRefusesAnAppThatIsNotTheIdentitys(t *testing.T) {
	home := t.TempDir()
	folder, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, nil), Home: func() (string, error) { return home, nil }}.Secrets()
	os.MkdirAll(folder, 0o755)
	write := func(path, text string) { os.WriteFile(path, []byte(text), 0o600) }
	write(filepath.Join(folder, "secrets.env"), "GITHUB_AGENT_APP_KEY_FILE=/k/app.pem\nGITHUB_OWNER_LOGIN=owner-x\n")
	write(filepath.Join(folder, "settings.one.env"), "GITHUB_AGENT_CLIENT_ID=Iv1.one\n")
	write(filepath.Join(folder, "secrets.two.env"), "LINEAR_CLIENT_ID=two\n")
	other := filepath.Join(home, "project.env")
	write(other, "GITHUB_AGENT_CLIENT_ID=Iv1.other\n")
	checkout := t.TempDir()
	write(filepath.Join(checkout, ".env"), "FOMO_IDENTITY=one\n")

	if got, err := LoadSettings(checkout, nil, home); err != nil || got.ClientID != "Iv1.one" {
		t.Fatalf("the identity's own App: %+v %v", got, err)
	}
	for _, environ := range [][]string{{"SECRETS_FILES=" + other}, {"GITHUB_AGENT_CLIENT_ID=Iv1.other"}} {
		_, err := LoadSettings(checkout, environ, home)
		if err == nil || errors.As(err, new(*NotSetError)) || !strings.Contains(err.Error(), "identity one") ||
			!strings.Contains(err.Error(), "GITHUB_AGENT_CLIENT_ID") || strings.Contains(err.Error(), "Iv1.") {
			t.Errorf("another App: %v", err)
		}
	}
	if got, err := LoadSettings(t.TempDir(), []string{"FOMO_IDENTITY=two", "GITHUB_AGENT_CLIENT_ID=Iv1.other"}, home); err != nil || got.ClientID != "Iv1.other" {
		t.Errorf("an identity whose own files name no App: %+v %v", got, err)
	}
}
