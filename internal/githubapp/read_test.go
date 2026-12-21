package githubapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

func (s *stub) lastTarget() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log[len(s.log)-1].Target
}

func closedPull(number int, merged, updated string) map[string]any {
	var mergedAt any
	if merged != "" {
		mergedAt = merged
	}
	return map[string]any{"number": number, "merged_at": mergedAt, "updated_at": updated}
}

// Claim 7: recent merges are the newest by merge time, across pages. A pull request merged long ago and touched since
// is on the first page; the newer merge is on the second.
func TestRecentMergesAreTheNewestByMergeTimeAcrossPages(t *testing.T) {
	s := newStub(t)
	day := func(n int) string {
		return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n).Format(time.RFC3339)
	}
	page1 := []map[string]any{closedPull(1, day(1), day(30))} // merged on the 1st, commented on the 30th
	for i := 0; i < perPage-1; i++ {
		page1 = append(page1, closedPull(2+i, day(2+i%20), day(29-i%5)))
	}
	page2 := []map[string]any{closedPull(500, day(28), day(25)), closedPull(501, "", day(24))} // merged late, updated earlier
	s.route("GET /repos/o/r/pulls", func(w http.ResponseWriter, _ map[string]any) {
		if strings.Contains(s.lastTarget(), "page=2") {
			json.NewEncoder(w).Encode(page2)
			return
		}
		json.NewEncoder(w).Encode(page1)
	})
	got, err := s.client(t, ReadWrite).RecentMerges(ctx, "main")
	if err != nil || len(got) != 30 {
		t.Fatalf("%d merges, %v", len(got), err)
	}
	if got[0].Number != 500 {
		t.Errorf("the newest merge is #%d, not the one on page 2", got[0].Number)
	}
	for i := 1; i < len(got); i++ {
		if got[i].MergedAt.After(got[i-1].MergedAt) {
			t.Fatalf("not newest first at %d", i)
		}
	}
	for _, p := range got {
		if p.Number == 501 || p.Number == 1 {
			t.Errorf("#%d should not be among the 30 newest merges", p.Number)
		}
	}
}

func (s *stub) lastRequest() seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log[len(s.log)-1]
}

// A poll re-asks with the kept ETag and, on a 304, reads the kept body; a changed reply replaces it.
func TestAConditionalReadSendsTheETagAndKeepsTheBodyOnA304(t *testing.T) {
	s := newStub(t)
	version, asked := 1, []string{}
	s.route("GET /repos/o/r/pulls", func(w http.ResponseWriter, _ map[string]any) {
		last := s.lastRequest()
		s.mu.Lock()
		asked = append(asked, last.IfNoneMatch)
		s.mu.Unlock()
		tag := fmt.Sprintf(`"v%d"`, version)
		if last.IfNoneMatch == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", tag)
		json.NewEncoder(w).Encode([]map[string]any{{"number": 10 * version}})
	})
	c := s.client(t, ReadWrite)
	var numbers []int
	for i := 0; i < 3; i++ {
		if i == 2 {
			version = 2
		}
		prs, err := c.OpenPulls(ctx)
		if err != nil || len(prs) != 1 {
			t.Fatalf("read %d: %v %v", i, prs, err)
		}
		numbers = append(numbers, prs[0].Number)
	}
	if fmt.Sprint(numbers) != "[10 10 20]" || fmt.Sprint(asked) != `[ "v1" "v1"]` {
		t.Errorf("bodies %v, ETags sent %q", numbers, asked)
	}
}

func TestACallIsCutAtItsTimeLimit(t *testing.T) {
	s := newStub(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s.route("GET /repos/o/r/pulls/3", func(w http.ResponseWriter, _ map[string]any) { <-release })
	c := s.client(t, ReadWrite)
	c.Limit = 50 * time.Millisecond
	started := time.Now()
	_, err := c.Pull(ctx, 3)
	if err == nil || time.Since(started) > 5*time.Second {
		t.Fatalf("a call that hung was not cut: %v after %v", err, time.Since(started))
	}
}

func TestPostStatusCutsTheDescriptionAtOneHundredFortyCharacters(t *testing.T) {
	s := newStub(t)
	s.json("POST /repos/o/r/statuses/abc", 201, map[string]any{})
	c := s.client(t, StatusWrite)
	long := strings.Repeat("é", 200)
	if err := c.PostStatus(ctx, "abc", "landing/tests", "error", long, "https://example.invalid/x"); err != nil {
		t.Fatal(err)
	}
	if err := c.PostStatus(ctx, "abc", "landing/tests", "pending", "short", ""); err != nil {
		t.Fatal(err)
	}
	reqs := s.requests()
	first, second := reqs[0].Body, reqs[1].Body
	if got := first["description"].(string); got != strings.Repeat("é", 140) || first["target_url"] != "https://example.invalid/x" || first["state"] != "error" || first["context"] != "landing/tests" {
		t.Errorf("first status %v", first)
	}
	if _, has := second["target_url"]; has || second["description"] != "short" {
		t.Errorf("a status with no address has a target: %v", second)
	}
}

func TestClosePullClosesTheNumberedPullRequestAndNothingElse(t *testing.T) {
	s := newStub(t)
	s.json("PATCH /repos/o/r/pulls/12", 200, map[string]any{})
	if err := s.client(t, StatusWrite).ClosePull(ctx, 12); err != nil {
		t.Fatal(err)
	}
	reqs := s.requests()
	last := reqs[len(reqs)-1]
	if last.Method != "PATCH" || last.Target != "/repos/o/r/pulls/12" || !reflect.DeepEqual(last.Body, map[string]any{"state": "closed"}) {
		t.Errorf("the request was %+v", last)
	}
}

func TestTheQueuesReadsAskGitHubTheRightQuestions(t *testing.T) {
	s := newStub(t)
	s.json("GET /repos/o/r/pulls/7", 200, map[string]any{"number": 7, "state": "open", "mergeable": true, "merged_at": nil, "head": map[string]any{"sha": "h1", "repo": nil}})
	s.json("GET /repos/o/r/git/ref/heads/main", 200, map[string]any{"object": map[string]any{"sha": "tip"}})
	s.json("GET /repos/o/r/compare/h1...tip", 200, map[string]any{"ahead_by": 2})
	s.json("GET /repos/o/r/compare/h2...tip", 200, map[string]any{"ahead_by": 0})
	s.json("PUT /repos/o/r/pulls/7/update-branch", 202, map[string]any{})
	s.json("PUT /repos/o/r/pulls/8/update-branch", 422, map[string]any{"message": "merge conflict"})
	s.json("GET /app", 200, map[string]any{"slug": "acme-landing"})
	s.json("GET /repos/o/r/pulls/7/commits", 200, []map[string]any{{"commit": map[string]any{"message": "one\n\nbody"}}, {"commit": map[string]any{"message": "two"}}})
	s.json("POST /repos/o/r/issues/7/comments", 201, map[string]any{"html_url": "https://example.invalid/c/1"})
	s.route("POST /graphql", func(w http.ResponseWriter, body map[string]any) {
		decision := "REVIEW_REQUIRED"
		if body["variables"].(map[string]any)["id"] == "kept" {
			decision = "APPROVED"
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"node": map[string]any{"reviewDecision": decision}}})
	})
	c := s.client(t, StatusWrite)

	pr, err := c.Pull(ctx, 7)
	if err != nil || pr.Number != 7 || pr.Head.SHA != "h1" || pr.Head.Repo.FullName != "" || pr.Merged() || pr.Mergeable == nil || !*pr.Mergeable {
		t.Errorf("pull %+v %v", pr, err)
	}
	if sha, err := c.BranchSHA(ctx, "main"); err != nil || sha != "tip" {
		t.Errorf("branch head %q %v", sha, err)
	}
	for head, want := range map[string]bool{"h1": true, "h2": false} {
		if got, err := c.Behind(ctx, head, "tip"); err != nil || got != want {
			t.Errorf("behind %s: %v %v", head, got, err)
		}
	}
	if err := c.UpdateBranch(ctx, 7, "h1"); err != nil {
		t.Errorf("update: %v", err)
	}
	if body := s.lastRequest(); body.Method != "PUT" {
		t.Errorf("update sent %s", body.Method)
	}
	var refused *APIError
	if err := c.UpdateBranch(ctx, 8, "h1"); !errors.As(err, &refused) || refused.Status != 422 {
		t.Errorf("a refused update gave %v", err)
	}
	if login, err := c.BotLogin(ctx); err != nil || login != "acme-landing[bot]" {
		t.Errorf("bot login %q %v", login, err)
	}
	if got, err := c.CommitMessages(ctx, 7); err != nil || fmt.Sprint(got) != "[one\n\nbody two]" {
		t.Errorf("commit messages %q %v", got, err)
	}
	if url, err := c.PostCommentAt(ctx, 7, "hi"); err != nil || url != "https://example.invalid/c/1" {
		t.Errorf("comment address %q %v", url, err)
	}
	for id, want := range map[string]bool{"kept": true, "other": false} {
		if got, err := c.ApprovalPreserved(ctx, id); err != nil || got != want {
			t.Errorf("approval preserved for %s: %v %v", id, got, err)
		}
	}
	waits := 0
	s.json("GET /repos/o/r/pulls/9", 200, map[string]any{"number": 9, "mergeable": nil})
	if got, err := c.Mergeable(ctx, 9, 3, func(time.Duration) { waits++ }); err != nil || got != nil || waits != 2 {
		t.Errorf("a mergeable GitHub never worked out: %v %v after %d waits", got, err, waits)
	}
}

func TestOpenPRsCarryTheirReviewsAndOnlyTheLabelAndDismissalEvents(t *testing.T) {
	s := newStub(t)
	s.json("GET /repos/o/r/pulls", 200, []map[string]any{{"number": 3, "labels": []any{map[string]any{"name": "x"}}, "auto_merge": map[string]any{}, "head": map[string]any{"sha": "s", "ref": "wip/p", "repo": map[string]any{"full_name": "o/r"}}}})
	s.json("GET /repos/o/r/pulls/3/reviews", 200, []map[string]any{{"id": 11, "state": "APPROVED", "commit_id": "s", "submitted_at": "2026-12-19T10:00:00Z", "user": map[string]any{"login": "the-owner"}}})
	s.json("GET /repos/o/r/issues/3/events", 200, []map[string]any{
		{"event": "labeled", "created_at": "2026-12-19T10:01:00Z", "actor": map[string]any{"login": "the-owner"}, "label": map[string]any{"name": "x"}},
		{"event": "assigned"},
		{"event": "review_dismissed", "dismissed_review": map[string]any{"review_id": 11, "state": "approved"}}})
	prs, err := s.client(t, ReadWrite).OpenPRs(ctx)
	if err != nil || len(prs) != 1 {
		t.Fatalf("%v %v", prs, err)
	}
	pr := prs[0]
	if !pr.AutoMergeOn() || !pr.HasLabel("x") || pr.Head.Repo.FullName != "o/r" || len(pr.Reviews) != 1 || pr.Reviews[0].User.Login != "the-owner" || pr.Reviews[0].ID != 11 ||
		len(pr.Events) != 2 || pr.Events[0].Label.Name != "x" || pr.Events[1].DismissedReview.ReviewID != 11 {
		t.Errorf("pull request %+v", pr)
	}
}

// pushRig is a checkout whose origin is a local bare repository.
func pushRig(t *testing.T) (c *Client, p gitfixture.Project) {
	p = gitfixture.New(t, map[string]string{"f.txt": "one\n"}, nil)
	return newStub(t).client(t, ContentsWrite), p
}

func commit(t *testing.T, dir, text string) string {
	gitfixture.Write(t, dir, "f.txt", text)
	gitfixture.Git(t, dir, "commit", "-aqm", text)
	return gitfixture.Git(t, dir, "rev-parse", "HEAD")
}

// Claim 6: a push of several refs is all or nothing.
func TestAPushOfSeveralRefsIsAllOrNothing(t *testing.T) {
	c, p := pushRig(t)
	good := commit(t, p.Main, "two\n")
	gitfixture.Git(t, p.Main, "tag", "-a", "rel", "-m", "rel")
	refs := []RefPush{{Src: "HEAD", Dst: "refs/heads/main"}, {Src: "refs/tags/rel", Dst: "refs/tags/rel"}}
	if _, err := c.PushRefs(ctx, p.Main, true, refs...); err != nil {
		t.Fatal(err)
	}
	if got := gitfixture.Git(t, p.Origin, "rev-parse", "refs/heads/main"); got != good || gitfixture.Git(t, p.Origin, "tag", "--list", "rel") != "rel" {
		t.Fatalf("a push that can be made was not: main %s", got)
	}

	// Another session moved main: this main no longer descends from it, so main is refused, and the tag must not go.
	gitfixture.Git(t, p.Main, "reset", "-q", "--hard", "HEAD~1")
	commit(t, p.Main, "three\n")
	gitfixture.Git(t, p.Main, "tag", "-a", "rel2", "-m", "rel2")
	refs = []RefPush{{Src: "HEAD", Dst: "refs/heads/main"}, {Src: "refs/tags/rel2", Dst: "refs/tags/rel2"}}
	if out, err := c.PushRefs(ctx, p.Main, true, refs...); err == nil {
		t.Fatalf("a refused ref did not fail the push: %s", out)
	}
	if got := gitfixture.Git(t, p.Origin, "tag", "--list", "rel2"); got != "" {
		t.Errorf("half the push was made: tag %q is on the origin", got)
	}
	if got := gitfixture.Git(t, p.Origin, "rev-parse", "refs/heads/main"); got != good {
		t.Errorf("main moved to %s", got)
	}
}

// Claim 6: a delete leased to the landed head leaves a branch pushed to since.
func TestALeasedDeleteLeavesAMovedBranch(t *testing.T) {
	c, p := pushRig(t)
	landed := gitfixture.Git(t, p.Main, "rev-parse", "HEAD")
	gitfixture.Git(t, p.Main, "push", "origin", "HEAD:refs/heads/wip/x")
	moved := commit(t, p.Main, "later\n")
	gitfixture.Git(t, p.Main, "push", "origin", "HEAD:refs/heads/wip/x")

	if _, err := c.PushRefs(ctx, p.Main, false, RefPush{Dst: "refs/heads/wip/x", Lease: landed}); err == nil {
		t.Fatal("the delete of a branch that moved was made")
	}
	if got := gitfixture.Git(t, p.Origin, "rev-parse", "refs/heads/wip/x"); got != moved {
		t.Fatalf("the moved branch is at %s, want %s", got, moved)
	}
	if _, err := c.PushRefs(ctx, p.Main, false, RefPush{Dst: "refs/heads/wip/x", Lease: moved}); err != nil {
		t.Fatalf("the delete of the branch at its leased head: %v", err)
	}
	if got := gitfixture.Git(t, p.Origin, "branch", "--list", "wip/x"); got != "" {
		t.Errorf("the branch is still there: %q", got)
	}
}

func TestSSHRemotesAreRewrittenToHTTPSAndOthersKept(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:o/r.git":       "https://github.com/o/r.git",
		"ssh://git@github.com/o/r.git": "https://github.com/o/r.git",
		"https://github.com/o/r.git":   "https://github.com/o/r.git",
		"/srv/git/origin.git":          "/srv/git/origin.git",
		"git@example.invalid:o/r.git":  "git@example.invalid:o/r.git",
	} {
		if got := HTTPSURL(in); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

// The audit's limits ask for a pull request's commits with parents and tree, its files with their status, whether a commit is
// on the target, and the merge names the head it checked.
func TestTheAuditsReadsAndItsMergeAskGitHubTheRightQuestions(t *testing.T) {
	s := newStub(t)
	s.json("GET /repos/o/r/pulls/7/commits", 200, []map[string]any{{"sha": "m1", "parents": []map[string]any{{"sha": "p1"}, {"sha": "p2"}},
		"commit": map[string]any{"message": "update", "tree": map[string]any{"sha": "t1"}}}})
	s.json("GET /repos/o/r/pulls/7/files", 200, []map[string]any{{"filename": "a.md", "status": "modified"},
		{"filename": "n.md", "status": "renamed", "previous_filename": "o.md"}})
	s.json("GET /repos/o/r/compare/on...main", 200, map[string]any{"status": "ahead"})
	s.json("GET /repos/o/r/compare/off...main", 200, map[string]any{"status": "diverged"})
	s.json("PUT /repos/o/r/pulls/7/merge", 200, map[string]any{"merged": true})
	c := s.client(t, ContentsWrite)
	commits, err := c.PullCommits(ctx, 7)
	if want := []Commit{{SHA: "m1", Parents: []string{"p1", "p2"}, Tree: "t1", Message: "update"}}; err != nil || !reflect.DeepEqual(commits, want) {
		t.Fatalf("commits %+v, %v", commits, err)
	}
	files, err := c.PullFiles(ctx, 7)
	if want := []PullFile{{Name: "a.md", Status: "modified"}, {Name: "n.md", Status: "renamed", Previous: "o.md"}}; err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("files %+v, %v", files, err)
	}
	if on, err := c.OnBranch(ctx, "on", "main"); err != nil || !on {
		t.Errorf("a commit behind the target: %v, %v", on, err)
	}
	if on, err := c.OnBranch(ctx, "off", "main"); err != nil || on {
		t.Errorf("a diverged commit: %v, %v", on, err)
	}
	if err := c.MergePull(ctx, 7, "h1", "Land x"); err != nil {
		t.Fatal(err)
	}
	last := s.requests()[len(s.requests())-1]
	if last.Method != "PUT" || last.Body["sha"] != "h1" || last.Body["merge_method"] != "merge" || last.Body["commit_title"] != "Land x" {
		t.Errorf("merge request %+v", last)
	}
}
