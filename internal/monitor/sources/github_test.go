package sources

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

const apiRoot = "https://api.github.com"

// testBots are the names the shared samples are written with.
var testBots = results.Bots{Landing: "acme-landing[bot]", Session: "acme-session[bot]", Result: "acme-result", Review: "acme-review"}

func repoOf(project string) Repo {
	return Repo{Project: project, Repository: "acme/" + project, Landing: true, Target: "main", Bots: testBots}
}

// keyFile is an App key written for the test; the file is the only place its text is.
func keyFile(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "app.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func secretsOf(values map[string]string) Secrets {
	return func() (map[string]string, error) { return values, nil }
}

// githubFor is the project's GitHub with the App's installation and token recorded, and the other recorded answers given.
func githubFor(t *testing.T, repo Repo, routes map[string]recorded) (*GitHub, *fakeHTTP) {
	t.Helper()
	all := map[string]recorded{
		"GET " + apiRoot + "/repos/" + repo.Repository + "/installation": okReply(`{"id": 7}`),
		"POST " + apiRoot + "/app/installations/7/access_tokens":         okReply(`{"token": "ghs_secrettoken", "expires_at": "2026-12-04T11:00:00Z"}`),
	}
	for k, v := range routes {
		all[k] = v
	}
	h := &fakeHTTP{routes: all}
	secrets := secretsOf(map[string]string{keyGitHubClient: "Iv1.abc", keyGitHubKeyFile: keyFile(t), keyGitHubOwner: "owner"})
	return NewGitHub(repo, GitHubDeps{Secrets: secrets, HTTP: h.client(), Now: func() time.Time { return now }}), h
}

func comment(login, created, body string, pr int) string {
	b, _ := json.Marshal(map[string]any{"user": map[string]string{"login": login}, "created_at": created, "updated_at": created, "body": body,
		"issue_url": fmt.Sprintf("%s/repos/acme/app/issues/%d", apiRoot, pr)})
	return string(b)
}

func pull(number int, ref, merged, updated string) string {
	m := "null"
	if merged != "" {
		m = `"` + merged + `"`
	}
	return fmt.Sprintf(`{"number": %d, "node_id": "node-%[1]d", "html_url": "https://github.com/acme/app/pull/%[1]d", "head": {"ref": %[2]q, "sha": "abc"}, "base": {"ref": "main"}, "merged_at": %[3]s, "updated_at": %[4]q, "created_at": %[4]q}`,
		number, ref, m, updated)
}

func TestHistoryJoinsAnOlderPassingRunToTheMergedHeadAndSpendCountsItOnce(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	const head = "0123456789abcdef0123456789abcdef01234567"
	tested, receipt := formats.Sample(t, "result-tests-passed.md"), formats.Sample(t, "result-merge-receipt.md")
	passing := comment(testBots.Landing, "2026-12-04T10:12:30Z", tested, 43) // its run started 10:00:00
	merged := comment(testBots.Landing, "2026-12-10T08:01:00Z", receipt, 43)
	failed := comment(testBots.Landing, "2026-12-10T07:00:00Z", formats.Sample(t, "result-not-landed.md"), 43)
	unmerged := comment(testBots.Landing, "2026-12-10T07:10:00Z", tested, 42)
	pr := strings.Replace(pull(43, "wip/plan-219-open", "2026-12-10T08:00:00Z", "2026-12-10T08:00:00Z"), `"sha": "abc"`, `"sha": "`+head+`"`, 1)
	g, _ := githubFor(t, repoOf("app"), map[string]recorded{
		"GET " + api + "/pulls?state=all&sort=updated&direction=desc&per_page=100":       okReply("[" + pr + "]"),
		"GET " + api + "/issues/comments?since=2026-12-08T00:00:00Z&per_page=100&page=1": okReply("[" + strings.Join([]string{merged, failed, unmerged}, ",") + "]"),
		"GET " + api + "/issues/43/comments?per_page=100&page=1":                         okReply("[" + strings.Join([]string{passing, failed, merged}, ",") + "]"),
	})
	history, err := ReadMergedPullRequests(g, time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))
	if err != nil || len(history.PRs) != 1 || history.PRs[0].Plan != "plan-219-open" || history.PRs[0].Cost == nil || *history.PRs[0].Cost != 0.30 ||
		history.PRs[0].Seconds == nil || *history.PRs[0].Seconds != 750 ||
		len(history.Runs) != 1 || history.Runs[0].Outcome != "tests_failed" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	var comments []results.Comment
	if err := json.Unmarshal([]byte("["+passing+","+merged+"]"), &comments); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]results.Spend{"2026-12-04": {Kind: "merges", Cost: 0.30, Runs: 1}, "2026-12-10": {Kind: "merges"}} {
		spend, err := results.DaySpend(day, comments, nil, testBots)
		if err != nil || spend[0] != want {
			t.Errorf("%s = %+v, %v; want %+v", day, spend, err, want)
		}
	}
}

func mergedPull(number int, merged, ref, sha string) githubapp.Pull {
	var p githubapp.Pull
	p.Number = number
	p.MergedAt, _ = time.Parse(time.RFC3339, merged)
	p.Head.Ref, p.Head.SHA = ref, sha
	return p
}

func TestARowsRunningTimeIsFromTheSameResultAsItsCostFromItsRunIDsStartToItsCommentAndNoneWhenItCannotBeTold(t *testing.T) {
	cost := 0.25
	result := func(pr int, outcome, runID, at, head string) results.LandingResult {
		return results.LandingResult{Marker: results.Marker{RunID: runID, CostUSD: &cost, ApprovedHead: head}, At: at, PR: pr, Outcome: outcome}
	}
	page := []githubapp.Pull{
		mergedPull(1, "2026-12-11T15:00:00Z", "wip/a", "h1"), mergedPull(2, "2026-12-11T14:00:00Z", "wip/b", "h2"),
		mergedPull(3, "2026-12-11T13:00:00Z", "wip/c", "h3"), mergedPull(4, "2026-12-11T12:00:00Z", "wip/d", "h4"),
	}
	found := []results.LandingResult{
		result(1, "tested", "20261211-090000-plan-1-aaaaaaa", "2026-12-11T09:20:00Z", "h1"), // an older run, outdone by the landed one
		result(1, "landed", "20261211-142614-plan-1-aaaaaaa", "2026-12-11T14:40:19Z", "h1"),
		result(2, "tested", "20261211-130000-plan-2-bbbbbbb", "2026-12-11T13:05:00Z", "h2"),
		result(3, "tested", "not-a-run-id", "2026-12-11T12:30:00Z", "h3"),
		result(4, "tested", "20261211-120000-plan-4-ddddddd", "2026-12-11T11:00:00Z", "h4"), // posted before its start: not told
		result(5, "suite_red", "20261211-100000-plan-5-eeeeeee", "2026-12-11T10:30:00Z", ""),
		result(6, "stopped", "", "2026-12-11T10:00:00Z", ""),
	}
	prs, runs := mergedAndNotLanded("acme/app", "main", page, page, found, "2026-12-11T00:00:00Z")
	seconds := func(s *float64) any {
		if s == nil {
			return nil
		}
		return *s
	}
	got := []any{}
	for _, pr := range prs {
		got = append(got, seconds(pr.Seconds))
	}
	for _, run := range runs {
		got = append(got, seconds(run.Seconds))
	}
	want := []any{845.0, 300.0, nil, nil, 1800.0, nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("seconds = %v, want %v", got, want)
	}
}

// Claim: a merge with no landing result (a hand merge, or a result older than the window) is still a merge: its name and time, and no cost or
// time, never a zero.
func TestAMergeWithNoLandingResultIsStillAMergeWithItsNameAndTimeAndNoCostOrTime(t *testing.T) {
	page := []githubapp.Pull{mergedPull(7, "2026-12-11T15:00:00Z", "wip/plan-7-by-hand", "h7")}
	prs, runs := mergedAndNotLanded("acme/app", "main", page, page, nil, "2026-12-11T00:00:00Z")
	if len(prs) != 1 || prs[0].Plan != "plan-7-by-hand" || !prs[0].MergedAt.Equal(time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)) || prs[0].Cost != nil || prs[0].Seconds != nil || prs[0].Landed || len(runs) != 0 {
		t.Errorf("merges %+v, runs %+v", prs, runs)
	}
}

// Claim: only the landing bot's result of the pull request's current head is its cost: a result of an older head, or one a person wrote
// with the same marker, is no cost.
func TestOnlyTheLandingBotsResultOnTheCurrentHeadGivesAMergeItsCost(t *testing.T) {
	cost := 0.25
	result := func(outcome, head string) results.LandingResult {
		return results.LandingResult{Marker: results.Marker{RunID: "20261211-130000-plan-2-bbbbbbb", CostUSD: &cost, ApprovedHead: head}, At: "2026-12-11T13:05:00Z", PR: 2, Outcome: outcome}
	}
	page := []githubapp.Pull{mergedPull(2, "2026-12-11T14:00:00Z", "wip/b", "head-now")}
	prs, _ := mergedAndNotLanded("acme/app", "main", page, page, []results.LandingResult{result("tested", "head-before")}, "2026-12-11T00:00:00Z")
	if prs[0].Cost != nil {
		t.Errorf("a pass of an older head is no cost of the merge: %+v", prs[0])
	}
	if prs[0].Landed {
		t.Errorf("a result of an older head is no landing result of the merge: %+v", prs[0])
	}
	if prs, _ = mergedAndNotLanded("acme/app", "main", page, page, []results.LandingResult{result("tested", "head-now")}, "2026-12-11T00:00:00Z"); !prs[0].Landed || prs[0].Cost == nil || *prs[0].Cost != 0.25 {
		t.Errorf("a pass of the current head is the merge's cost: %+v", prs[0])
	}
	person := results.Comment{Body: `<!-- acme-result: {"run_id":"20261211-130000-x","cost_usd":9,"approved_head":"head-now"} -->`, CreatedAt: "2026-12-11T13:05:00Z", IssueURL: "x/issues/2"}
	person.User.Login = "a-person"
	if got, err := results.LandingResults([]results.Comment{person}, testBots); err != nil || len(got) != 0 {
		t.Errorf("a person's comment with the marker is no result: %+v %v", got, err)
	}
}

func TestTheCommentQueryStartsAtMidnightUTCOfTheOldestShownMergeOrTwoDaysBackIfEarlier(t *testing.T) {
	checked := time.Date(2026, 12, 4, 10, 8, 0, 0, time.UTC)
	cases := []struct {
		name, oldest, since, display string
	}{
		{"a recent merge: two days back is earlier", "2026-12-04T05:00:00Z", "2026-12-02T00:00:00Z", "2026-12-04T00:00:00Z"},
		{"a merge exactly two days back", "2026-12-02T23:59:00Z", "2026-12-02T00:00:00Z", "2026-12-02T00:00:00Z"},
		{"an older merge: its own day is earlier", "2026-11-28T13:00:00Z", "2026-11-28T00:00:00Z", "2026-11-28T00:00:00Z"},
		{"no merge: today, widened to two days back", "", "2026-12-02T00:00:00Z", "2026-12-04T00:00:00Z"},
	}
	for _, c := range cases {
		since, display := CommentWindow(c.oldest, checked)
		if since != c.since || display != c.display {
			t.Errorf("%s: since %s display %s, want %s %s", c.name, since, display, c.since, c.display)
		}
	}
}

func TestMergedPullRequestsAreReadFromOnePageAndTheWideCommentQueryAndANotModifiedAnswerReusesTheLastOne(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	pulls := "GET " + api + "/pulls?state=all&sort=updated&direction=desc&per_page=100"
	comments := "GET " + api + "/issues/comments?since=2026-12-02T00:00:00Z&per_page=100&page=1"
	landed, notLanded := formats.Sample(t, "result-landed.md"), formats.Sample(t, "result-not-landed.md")
	g, h := githubFor(t, repoOf("app"), map[string]recorded{
		pulls: {200, map[string]string{"ETag": `W/"p1"`}, "[" + strings.Join([]string{
			pull(43, "wip/plan-219-open", "", "2026-12-04T09:00:00Z"), pull(42, "wip/plan-218-go", "2026-12-04T08:00:00Z", "2026-12-04T08:00:00Z"),
			strings.Replace(pull(41, "wip/plan-217-x", "2026-12-03T10:00:00Z", "2026-12-03T10:00:00Z"), `"ref": "main"`, `"ref": "side"`, 1)}, ",") + "]"},
		comments: {200, map[string]string{"ETag": `W/"c1"`}, "[" + strings.Join([]string{
			comment(testBots.Landing, "2026-12-04T08:01:00Z", landed, 42),
			comment(testBots.Landing, "2026-12-03T09:00:00Z", notLanded, 41),
			comment(testBots.Landing, "2026-12-02T12:00:00Z", notLanded, 40), // read for the idle warning, not shown
			comment("someone", "2026-12-04T08:02:00Z", notLanded, 41)}, ",") + "]"},
	})
	got, err := ReadMergedPullRequests(g, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PRs) != 2 || got.PRs[0].Number != 42 || got.PRs[0].Plan != "plan-218-go" || got.PRs[0].Cost == nil || *got.PRs[0].Cost != 0.21 || got.PRs[1].Number != 41 || got.PRs[1].Cost != nil {
		t.Errorf("merged, newest first, each with the cost of its landed comment: %+v", got.PRs)
	}
	if len(got.PRs) == 2 && (got.PRs[0].Base != "main" || !got.PRs[0].IntoTarget || got.PRs[1].Base != "side" || got.PRs[1].IntoTarget) {
		t.Errorf("each with its base branch, and whether that is the project's target: %+v", got.PRs)
	}
	if len(got.Runs) != 1 || got.Runs[0].Number != 41 || got.Runs[0].Outcome != "tests_failed" || got.Runs[0].Cause != "test defect" || got.Runs[0].Plan != "plan-217-x" {
		t.Errorf("only the run that did not land and is inside the shown range: %+v", got.Runs)
	}
	a := got.Activity
	if a == nil || a.Latest == nil || !a.Latest.Equal(time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)) || a.LatestPR != 42 || !a.CoveredSince.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("activity: %+v", a)
	}

	h.routes[pulls] = recorded{status: http.StatusNotModified}
	h.routes[comments] = recorded{status: http.StatusNotModified}
	again, err := ReadMergedPullRequests(g, now)
	if err != nil || len(again.PRs) != 2 || len(again.Runs) != 1 {
		t.Fatalf("a 304 must give the last answer: %+v %v", again, err)
	}
	var sent []string
	for _, r := range h.seen[len(h.seen)-2:] {
		sent = append(sent, r.Header.Get("If-None-Match"))
	}
	if strings.Join(sent, " ") != `W/"p1" W/"c1"` {
		t.Errorf("the kept ETags are sent: %q", sent)
	}
	mints := 0
	for _, u := range h.urls() {
		if strings.HasPrefix(u, "POST") {
			mints++
		}
	}
	if mints != 1 {
		t.Errorf("the installation token is minted once and reused: %d", mints)
	}
	var grant struct {
		Permissions map[string]string `json:"permissions"`
	}
	for i, r := range h.seen {
		if r.Method == "POST" {
			_ = json.Unmarshal([]byte(h.bodies[i]), &grant)
		}
	}
	for name, level := range grant.Permissions {
		if level != "read" {
			t.Errorf("the monitor's token reads only: %s is %s", name, level)
		}
	}
	if grant.Permissions["pull_requests"] != "read" || grant.Permissions["issues"] != "read" || grant.Permissions["statuses"] != "read" {
		t.Errorf("the token asks for what the readings need: %v", grant.Permissions)
	}
}

func TestAFullPageOfPullRequestsCoversOnlyFromItsOldestUpdateAndATimeThatCannotBeReadMeansNoActivity(t *testing.T) {
	since := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	checked := time.Date(2026, 12, 4, 10, 8, 0, 0, time.UTC)
	page := func(updated time.Time) []githubapp.Pull {
		out := make([]githubapp.Pull, MergedWindow)
		for i := range out {
			out[i] = githubapp.Pull{Number: i + 1, UpdatedAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)}
		}
		out[7].UpdatedAt = updated
		return out
	}
	full := historyActivity(page(time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)), nil, nil, since, checked)
	if full == nil || !full.CoveredSince.Equal(time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)) || full.Latest != nil {
		t.Errorf("a full page covers from its oldest update: %+v", full)
	}
	if historyActivity(page(time.Time{}), nil, nil, since, checked) != nil {
		t.Error("an update time that cannot be read means the activity is not known")
	}
	if short := historyActivity(page(time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC))[:3], nil, nil, since, checked); short == nil || !short.CoveredSince.Equal(since) {
		t.Errorf("a short page covers the whole range: %+v", short)
	}
}

func openRoutes(api string, mergeable string) map[string]recorded {
	return map[string]recorded{
		"GET " + api + "/pulls?state=open&per_page=100&page=1":     okReply("[" + pull(43, "wip/plan-219-open", "", "2026-12-04T09:00:00Z") + "]"),
		"GET " + api + "/pulls/43/reviews?per_page=100&page=1":     okReply(`[{"user": {"login": "owner"}, "state": "APPROVED", "commit_id": "abc", "submitted_at": "2026-12-04T09:30:00Z"}]`),
		"GET " + api + "/issues/43/events?per_page=100&page=1":     okReply(`[{"event": "labeled", "label": {"name": "bug"}}, {"event": "subscribed"}, {"event": "review_dismissed", "dismissed_review": {"review_id": 5}}]`),
		"GET " + api + "/commits/abc/statuses?per_page=100&page=1": okReply(`[{"context":"landing/tests","state":"success","creator":{"login":"acme-landing[bot]"}}]`),
		"GET " + api + "/pulls/43":                                 okReply(`{"number": 43, "mergeable": ` + mergeable + `}`),
	}
}

func TestOpenPullRequestsComeWithTheirReviewsEventsMergeabilityAndOnlyTheLandingBotsStatusesAndTheOwnersApprovalOfTheHead(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	routes := openRoutes(api, "true")
	routes["GET "+api+"/commits/abc/statuses?per_page=100&page=1"] = okReply(`[
		{"context":"landing/tests","state":"success","creator":{"login":"acme-landing[bot]"}},
		{"context":"other","state":"success","creator":{"login":"acme-landing[bot]"}},
		{"context":"landing/tests","state":"failure","creator":{"login":"someone-else[bot]"}},
		{"context":"landing/tests","state":"pending","creator":{"login":"acme-landing[bot]"}}]`)
	g, h := githubFor(t, repoOf("app"), routes)
	got, err := ReadPullRequests(g)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pulls) != 1 || got.Owner != "owner" || got.Target != "main" || !got.Landing {
		t.Fatalf("%+v", got)
	}
	pr := got.Pulls[0]
	if pr.Number != 43 || len(pr.Reviews) != 1 || len(pr.Events) != 2 || pr.Mergeable == nil || !*pr.Mergeable || len(pr.Statuses) != 2 ||
		pr.Statuses[0].State != "success" || pr.Statuses[1].State != "pending" || !pr.Approval.Equal(time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("%+v", pr)
	}
	for _, r := range h.seen {
		if r.Method != "GET" && !strings.Contains(r.URL.Path, "access_tokens") {
			t.Errorf("a question that is not a read: %s %s", r.Method, r.URL)
		}
	}
}

func TestAPullRequestConflictsWhenGitHubSaysItDoesNotMergeAndHasNoWordWhenItHasNotWorkedItOut(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	for mergeable, want := range map[string]string{"true": "true", "null": "nil", "false": "false"} {
		g, _ := githubFor(t, repoOf("app"), openRoutes(api, mergeable))
		got, err := ReadPullRequests(g)
		if err != nil {
			t.Fatal(err)
		}
		m := got.Pulls[0].Mergeable
		have := "nil"
		if m != nil {
			have = fmt.Sprint(*m)
		}
		if have != want {
			t.Errorf("GitHub says %s: read %s", mergeable, have)
		}
	}
}

// Claim: a project with no landing is read for its pull requests and merges only; no status is asked for.
func TestAProjectWithNoLandingAsksForNoStatusesAndNoApproval(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	repo := repoOf("app")
	repo.Landing = false
	routes := openRoutes(api, "true")
	delete(routes, "GET "+api+"/commits/abc/statuses?per_page=100&page=1")
	g, _ := githubFor(t, repo, routes)
	got, err := ReadPullRequests(g)
	if err != nil || len(got.Pulls) != 1 || got.Pulls[0].Statuses != nil || !got.Pulls[0].Approval.IsZero() || got.Landing {
		t.Errorf("%+v %v", got, err)
	}
}

// Claim: with three repositories listed and one that fails, the other two are shown with their own pull requests and merges, and the one
// that fails says "can't tell" for itself, with no key or token in its words.
func TestOneProjectFailingLeavesTheOtherTwoShownWithTheirOwnPullRequestsAndMerges(t *testing.T) {
	routes := map[string]recorded{}
	for _, name := range []string{"app", "lib"} {
		api := apiRoot + "/repos/acme/" + name
		for k, v := range openRoutes(api, "true") {
			routes[k] = v
		}
		routes["GET "+api+"/installation"] = okReply(`{"id": 7}`)
		routes["GET "+api+"/pulls?state=all&sort=updated&direction=desc&per_page=100"] = okReply("[" + pull(42, "wip/plan-218-go", "2026-12-04T08:00:00Z", "2026-12-04T08:00:00Z") + "]")
		routes["GET "+api+"/issues/comments?since=2026-12-02T00:00:00Z&per_page=100&page=1"] = okReply("[]")
	}
	routes["GET "+apiRoot+"/repos/acme/bad/installation"] = recorded{status: 401, body: `{"message": "Bad credentials ghs_secrettoken"}`}
	h := &fakeHTTP{routes: map[string]recorded{"POST " + apiRoot + "/app/installations/7/access_tokens": okReply(`{"token": "ghs_secrettoken", "expires_at": "2026-12-04T11:00:00Z"}`)}}
	for k, v := range routes {
		h.routes[k] = v
	}
	secrets := secretsOf(map[string]string{keyGitHubClient: "Iv1.abc", keyGitHubKeyFile: keyFile(t), keyGitHubOwner: "owner"})
	var sources []Source
	for _, name := range []string{"app", "bad", "lib"} {
		g := NewGitHub(repoOf(name), GitHubDeps{Secrets: secrets, HTTP: h.client(), Now: func() time.Time { return now }})
		sources = append(sources, PullRequestsSource(g), MergedPullRequestsSource(g, func() time.Time { return now }))
	}
	shown, failed := map[string]bool{}, map[string]Result{}
	for _, s := range sources {
		r := ReadSafely(s)
		switch kind, project := KindOf(r.Name); {
		case r.CantTell:
			failed[r.Name] = r
		case kind == "pulls":
			p, _ := Value[PullRequests](r)
			shown[r.Name] = p.Project == project && len(p.Pulls) == 1 && p.Repository == "acme/"+project
		default:
			m, _ := Value[MergedPullRequests](r)
			shown[r.Name] = m.Project == project && len(m.PRs) == 1
		}
	}
	for _, name := range []string{"pulls:app", "merged:app", "pulls:lib", "merged:lib"} {
		if !shown[name] {
			t.Errorf("%s is not shown: %+v", name, failed)
		}
	}
	if len(failed) != 2 || !failed["pulls:bad"].CantTell || !failed["merged:bad"].CantTell {
		t.Fatalf("the failing project says can't tell for itself only: %+v", failed)
	}
	for name, r := range failed {
		if strings.Contains(r.Why+r.Detail, "ghs_secrettoken") || !strings.Contains(r.Why, "GitHub refused the question (401)") {
			t.Errorf("%s: the failure is plain words and holds no token: %q / %q", name, r.Why, r.Detail)
		}
	}
}

func TestWithNoSecretsTheReadingsCantTellAndNameWhatIsMissingButNeverItsValue(t *testing.T) {
	g := NewGitHub(repoOf("app"), GitHubDeps{Secrets: secretsOf(map[string]string{keyGitHubClient: "Iv1.abc"}), Now: func() time.Time { return now }})
	r := ReadSafely(PullRequestsSource(g))
	if !r.CantTell || r.Why != "not set in the secrets files: "+keyGitHubKeyFile+", "+keyGitHubOwner || strings.Contains(r.Why+r.Detail, "Iv1.abc") {
		t.Errorf("%+v", r)
	}
}
