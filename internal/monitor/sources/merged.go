package sources

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

// planOf is the plan of the pull request's branch wip/<plan>, else the branch's own name.
func planOf(pr githubapp.Pull) string {
	if slug, ok := queue.PlanSlug(pr.Head.Ref); ok {
		return slug
	}
	return pr.Head.Ref
}

// MergedPullRequest is a pull request merged lately; Cost is the merge run's, from the landing's comment (nil when it gave none), and Seconds
// that run's running time (nil when it cannot be told). A merge with no landing result is still a merge: its name and time, and no cost.
type MergedPullRequest struct {
	Number   int
	Plan     string
	URL      string
	MergedAt time.Time
	Cost     *float64
	Seconds  *float64
	// Base is the branch it was merged into; IntoTarget whether that is the project's target.
	Base       string
	IntoTarget bool
	// Landed is whether a landing result was found for it. Without one the merge has no run to tell of; with one, a nil Cost or Seconds is
	// a figure that could not be read.
	Landed bool
}

// NotLanded is a merge run that did not land: the landing's outcome word and cause from its comment. Plan is empty when the pull request is
// outside the page read.
type NotLanded struct {
	Number  int
	Plan    string
	URL     string
	At      string
	Outcome string
	Cause   string
	Cost    *float64
	Seconds *float64
}

// runStart is the UTC start a landing's run id begins with (20261211-142614-...).
var runStart = regexp.MustCompile(`^(\d{8}-\d{6})-`)

// RunStart is the UTC start a run id names; false when it names none.
func RunStart(runID string) (time.Time, bool) {
	m := runStart.FindStringSubmatch(runID)
	if m == nil {
		return time.Time{}, false
	}
	start, err := time.Parse("20060102-150405", m[1])
	return start, err == nil
}

// RunSeconds is a landing run's running time: from the start its run id names to the time its result was posted; nil when either cannot be
// read or the result is before the start.
func RunSeconds(r results.LandingResult) *float64 { return runSeconds(r.RunID, r.At) }

// runSeconds is the time from the start a run id names to the time the run's comment was posted.
func runSeconds(runID, at string) *float64 {
	start, started := RunStart(runID)
	end, ok := utcInstant(at)
	if !started || !ok || end.Before(start) {
		return nil
	}
	seconds := end.Sub(start).Seconds()
	return &seconds
}

// ReviewRun is a review run that posted its result on a pull request: its pod's cost and its model's cost, the harness and the model as the
// run's marker names them (empty in an older marker), and the running time from the start in its run id to the comment.
type ReviewRun struct {
	Number    int
	Plan      string // empty when the pull request is outside the page read
	URL       string
	At        string // the comment's time, UTC ISO
	RunID     string
	PodCost   *float64
	ModelCost *float64
	Harness   string
	Model     string
	Seconds   *float64
}

// HistoryActivity is when the last merge completed and what the reading covers, for the idle warning. Latest is nil when nothing completed in
// what was read.
type HistoryActivity struct {
	Latest       *time.Time
	LatestPR     int
	CoveredSince time.Time
	CheckedAt    time.Time // the start of the poll, before either input was read
}

// MergedPullRequests are one repository's pull requests merged lately (newest first) and the merge runs that did not land since the oldest
// merge's day. Activity is nil when the times could not be told.
type MergedPullRequests struct {
	Project, Repository string
	PRs                 []MergedPullRequest
	Runs                []NotLanded
	Reviews             []ReviewRun
	Activity            *HistoryActivity
}

// redAfter is how long idle makes the idle warning red; the comments are read back this far so it can be told.
const redAfter = 48 * time.Hour

const midnight = "T00:00:00Z"

func utcInstant(text string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339Nano, text)
	return at.UTC(), err == nil
}

// CommentWindow is where the repository-wide comment query starts: midnight UTC of the oldest shown merge's day (or of today when none), or
// midnight UTC two days back when that is earlier, so the idle warning can see 48 hours. display is the first of the two the History tab shows
// from.
func CommentWindow(oldestMerge string, checkedAt time.Time) (since, display string) {
	day := checkedAt.UTC().Format("2006-01-02")
	if len(oldestMerge) >= 10 {
		day = oldestMerge[:10]
	}
	display = day + midnight
	since = min(display, checkedAt.UTC().Add(-redAfter).Format("2006-01-02")+midnight)
	return since, display
}

// historyActivity is the activity of what was read. A full page can omit merges older than its oldest update, so it covers only from there;
// any time that cannot be read means the activity is not known.
func historyActivity(page, merged []githubapp.Pull, attempts []results.LandingResult, since, checkedAt time.Time) *HistoryActivity {
	covered := since
	if len(page) >= MergedWindow {
		oldest := time.Time{}
		for i, pr := range page {
			if pr.UpdatedAt.IsZero() {
				return nil
			}
			if i == 0 || pr.UpdatedAt.Before(oldest) {
				oldest = pr.UpdatedAt
			}
		}
		covered = maxTime(since, oldest)
	}
	var latest time.Time
	number, found := 0, false
	see := func(at time.Time, n int) {
		if !found || at.After(latest) || (at.Equal(latest) && n > number) {
			latest, number, found = at, n, true
		}
	}
	for _, pr := range merged {
		see(pr.MergedAt, pr.Number)
	}
	for _, r := range attempts {
		at, ok := utcInstant(r.At)
		if !ok {
			return nil
		}
		see(at, r.PR)
	}
	a := &HistoryActivity{LatestPR: number, CoveredSince: covered, CheckedAt: checkedAt}
	if found {
		a.Latest = &latest
	}
	return a
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// ReadMergedPullRequests is one page of pull requests and one read of the comments, widened as needed to cover the 48-hour idle warning.
func ReadMergedPullRequests(g *GitHub, now time.Time) (MergedPullRequests, error) {
	c, err := g.api()
	if err != nil {
		return MergedPullRequests{}, err
	}
	repo, bots := g.Repo.Repository, g.Repo.Bots
	checkedAt := now.UTC()
	out := MergedPullRequests{Project: g.Repo.Project, Repository: repo}
	body, err := g.get(c, fmt.Sprintf("/repos/%s/pulls?state=all&sort=updated&direction=desc&per_page=%d", repo, MergedWindow))
	if err != nil {
		return out, err
	}
	var page []githubapp.Pull
	if json.Unmarshal(body, &page) != nil {
		return out, unavailable("GitHub's answer wasn't understood")
	}
	var merged []githubapp.Pull
	for _, pr := range page {
		if pr.Merged() {
			merged = append(merged, pr)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].MergedAt.After(merged[j].MergedAt) })
	oldest := ""
	if len(merged) > 0 {
		oldest = merged[len(merged)-1].MergedAt.UTC().Format(time.RFC3339)
	}
	since, display := CommentWindow(oldest, checkedAt)
	comments, err := getAll[results.Comment](g, c, "/repos/"+repo+"/issues/comments?since="+since)
	if err != nil {
		return out, err
	}
	landed, err := results.LandingResults(comments, bots)
	if err != nil {
		return out, unavailable("a result comment's marker wasn't understood")
	}
	var attempts []results.LandingResult
	for _, r := range landed {
		if r.PR != 0 && r.Outcome != "" && r.Outcome != "landed" && r.Outcome != "dry_run" {
			attempts = append(attempts, r)
		}
	}
	sinceTime, _ := utcInstant(since)
	out.Activity = historyActivity(page, merged, attempts, sinceTime, checkedAt)
	// A PR may wait for approval longer than the shared History comment window.
	if landed, err = g.withOlderTestResults(c, merged, landed); err != nil {
		return out, err
	}
	out.PRs, out.Runs = mergedAndNotLanded(repo, g.Repo.Target, page, merged, landed, display)
	out.Reviews = reviewRuns(repo, page, results.ReviewRuns(comments, bots), display)
	return out, nil
}

func (g *GitHub) withOlderTestResults(c *githubapp.Client, merged []githubapp.Pull, found []results.LandingResult) ([]results.LandingResult, error) {
	receipts := map[int]bool{}
	legacy := map[int]bool{}
	passed := map[int]string{}
	for _, r := range found {
		if r.Outcome == "landed" && r.RunID == "" && r.CostUSD == nil {
			receipts[r.PR] = true
		}
		if r.Outcome == "landed" && r.CostUSD != nil {
			legacy[r.PR] = true
		}
		if r.Outcome == "tested" {
			passed[r.PR] = r.ApprovedHead
		}
	}
	for _, pr := range merged {
		if !receipts[pr.Number] || legacy[pr.Number] || passed[pr.Number] == pr.Head.SHA {
			continue
		}
		comments, err := getAll[results.Comment](g, c, fmt.Sprintf("/repos/%s/issues/%d/comments", g.Repo.Repository, pr.Number))
		if err != nil {
			return nil, err
		}
		older, err := results.LandingResults(comments, g.Repo.Bots)
		if err != nil {
			return nil, unavailable("a result comment's marker wasn't understood")
		}
		for _, r := range older {
			if r.Outcome == "tested" {
				found = append(found, r)
			}
		}
	}
	return found, nil
}

func mergedAndNotLanded(repo, target string, page, merged []githubapp.Pull, found []results.LandingResult, display string) ([]MergedPullRequest, []NotLanded) {
	byNumber := map[int]githubapp.Pull{}
	for _, pr := range page {
		byNumber[pr.Number] = pr
	}
	ordered := append([]results.LandingResult(nil), found...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].At < ordered[j].At })
	landed := map[int]results.LandingResult{} // a later landed result's cost wins
	passed := map[int]results.LandingResult{}
	for _, r := range ordered {
		if r.Outcome == "landed" && r.CostUSD != nil {
			landed[r.PR] = r
		}
		if pr := byNumber[r.PR]; r.Outcome == "tested" && pr.Merged() && r.ApprovedHead != "" && r.ApprovedHead == pr.Head.SHA {
			passed[r.PR] = r
		}
	}
	var prs []MergedPullRequest
	for _, pr := range merged {
		row := MergedPullRequest{Number: pr.Number, Plan: planOf(pr), URL: pr.HTMLURL, MergedAt: pr.MergedAt.UTC(),
			Base: pr.Base.Ref, IntoTarget: pr.Base.Ref == target}
		r, ok := landed[pr.Number]
		if !ok {
			r, ok = passed[pr.Number]
		}
		row.Landed = ok
		if ok { // the running time comes from the result whose cost the row shows
			row.Cost, row.Seconds = r.CostUSD, RunSeconds(r)
		}
		prs = append(prs, row)
	}
	var runs []NotLanded
	for _, r := range found {
		if r.PR == 0 || r.Outcome == "" || r.Outcome == "landed" || r.Outcome == "tested" || r.Outcome == "dry_run" || r.At < display {
			continue
		}
		run := NotLanded{Number: r.PR, URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, r.PR), At: r.At, Outcome: r.Outcome, Cause: r.Cause, Cost: r.CostUSD, Seconds: RunSeconds(r)}
		if pr, ok := byNumber[r.PR]; ok {
			run.Plan, run.URL = planOf(pr), pr.HTMLURL
		}
		runs = append(runs, run)
	}
	return prs, runs
}

// reviewRuns are the review runs' comments from display on, with their pull request's plan and address when the page read has it.
func reviewRuns(repo string, page []githubapp.Pull, reviews []results.ReviewRun, display string) []ReviewRun {
	byNumber := map[int]githubapp.Pull{}
	for _, pr := range page {
		byNumber[pr.Number] = pr
	}
	var out []ReviewRun
	for _, r := range reviews {
		if r.PR == 0 || r.At < display {
			continue
		}
		run := ReviewRun{Number: r.PR, URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, r.PR), At: r.At, RunID: r.RunID, PodCost: r.CostUSD,
			ModelCost: r.ModelUSD, Harness: r.Harness, Model: r.Model, Seconds: runSeconds(r.RunID, r.At)}
		if pr, ok := byNumber[r.PR]; ok {
			run.Plan, run.URL = planOf(pr), pr.HTMLURL
		}
		out = append(out, run)
	}
	return out
}

// MergedPullRequestsSource asks every 60 s and when a merge run ends.
func MergedPullRequestsSource(g *GitHub, now func() time.Time) Source {
	return Named{N: SourceName("merged", g.Repo.Project), L: "Merged pull requests", Do: func() (any, error) { return ReadMergedPullRequests(g, now()) }}
}
