package prmarker_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/review/findings"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

const head = "0123456789abcdef0123456789abcdef01234567"

var marker = prmarker.Marker{Name: "example-catching", Logins: []string{"session-app[bot]", "answering-app[bot]"}}

type fakePR struct {
	comments []githubapp.Comment
	listErr  error
	postErr  error
	posted   []string
}

func (f *fakePR) ListComments(context.Context, int) ([]githubapp.Comment, error) {
	return f.comments, f.listErr
}

func (f *fakePR) PostComment(_ context.Context, _ int, body string) error {
	if f.postErr != nil {
		return f.postErr
	}
	f.posted = append(f.posted, body)
	return nil
}

func markerLine(h string) string {
	return `<!-- example-catching: {"run_id":"r1","cost_usd":0.4,"head":"` + h + `"} -->`
}

// Claim 1 and 6: a marker or a started note for another head does not refuse; one by the answering service's login does, also after a full page
// of other comments; one by a login outside the config, or not the last line, is not read.
func TestRefusalReadsOnlyTheConfigsLoginsAndTheHeadsMarker(t *testing.T) {
	filler := make([]githubapp.Comment, 100)
	for i := range filler {
		filler[i] = githubapp.Comment{Login: "person", Body: "text"}
	}
	for name, c := range map[string]struct {
		comment githubapp.Comment
		refused bool
	}{
		"another head":                {githubapp.Comment{Login: "session-app[bot]", Body: "x\n\n" + markerLine("ffffffffffffffffffffffffffffffffffffffff")}, false},
		"answering login":             {githubapp.Comment{Login: "answering-app[bot]", Body: "x\n\n" + markerLine(head)}, true},
		"login not in config":         {githubapp.Comment{Login: "person", Body: "x\n\n" + markerLine(head)}, false},
		"not the last line":           {githubapp.Comment{Login: "session-app[bot]", Body: markerLine(head) + "\nquoted?"}, false},
		"started note by the service": {githubapp.Comment{Login: "answering-app[bot]", Body: marker.StartedText(head)}, true},
		"started note by a person":    {githubapp.Comment{Login: "person", Body: marker.StartedText(head)}, false},
		"started note, another head":  {githubapp.Comment{Login: "answering-app[bot]", Body: marker.StartedText("ffffffffffffffffffffffffffffffffffffffff")}, false},
	} {
		pr := &fakePR{comments: append(append([]githubapp.Comment{}, filler...), c.comment)}
		why := marker.Refusal(context.Background(), pr, 7, head[:9])
		if (why != "") != c.refused {
			t.Errorf("%s: refusal %q, want refused=%v", name, why, c.refused)
		}
	}
	if why := marker.Refusal(context.Background(), &fakePR{listErr: errors.New("boom")}, 7, head); why == "" {
		t.Error("comments that cannot be read must refuse: a paid run could repeat one")
	}
}

func ranResult() result.Result {
	r := result.Result{RunID: "run-1", Head: head, Model: "m", Ran: true, Published: true,
		Counts: result.Counts{Confirmed: 1, Correctness: 2, EvidenceShown: 3, EvidenceGaps: 1, PushBack: 4},
		Cost:   result.Cost{ChargedUSD: 0.31, ModelUSD: 0.9}}
	return r
}

func write(t *testing.T, r result.Result) string {
	t.Helper()
	data, _ := json.Marshal(r)
	path := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Claim 3 and the step's "one comment with the marker": a run posts exactly one comment whose last line is the marker
// with the cost and counts; a run that leased a pod and failed posts one too; no result file (nothing leased) posts none.
func TestPostLeavesOneMarkerOfARunAndOfAPaidFailureAndNothingWhenNothingLeased(t *testing.T) {
	pr := &fakePR{}
	if posted, note := marker.Post(context.Background(), pr, 7, write(t, ranResult())); !posted || note != "" || len(pr.posted) != 1 {
		t.Fatalf("a run: %v %q %d", posted, note, len(pr.posted))
	}
	comment := pr.posted[0]
	last := comment[strings.LastIndex(comment, "\n")+1:]
	var fields map[string]any
	inner := strings.TrimSuffix(strings.TrimPrefix(last, "<!-- example-catching: "), " -->")
	if err := json.Unmarshal([]byte(inner), &fields); err != nil {
		t.Fatalf("last line %q: %v", last, err)
	}
	for k, want := range map[string]any{"run_id": "run-1", "head": head, "cost_usd": 0.31, "model_usd": 0.9, "harness": "pi", "model": "m", "confirmed": 1.0, "push_back": 4.0} {
		if fields[k] != want {
			t.Errorf("marker %s = %v, want %v", k, fields[k], want)
		}
	}
	if marker.Paid([]githubapp.Comment{{Login: "session-app[bot]", Body: comment}}, head) != "run-1" {
		t.Error("the comment a run posts is not read back as its marker")
	}

	failed := &fakePR{}
	r := ranResult()
	r.Ran, r.NotRun = false, "the harness failed (exit 1)"
	if posted, _ := marker.Post(context.Background(), failed, 7, write(t, r)); !posted || len(failed.posted) != 1 || !strings.Contains(failed.posted[0], `"cost_usd":0.31`) {
		t.Errorf("a failure after leasing: %v", failed.posted)
	}

	none := &fakePR{}
	if posted, note := marker.Post(context.Background(), none, 7, filepath.Join(t.TempDir(), "absent.json")); posted || note != "" || len(none.posted) != 0 {
		t.Errorf("no result file: %v %q %v", posted, note, none.posted)
	}
}

// Claim 4: the comment holds the headline, counts, cost and marker only: no finding, path, plan, branch, link or output.
func TestCommentHoldsNoPromptPlanFindingPathOrLink(t *testing.T) {
	r := ranResult()
	r.Plan, r.Branch, r.Record = "SENTINEL-plan", "wip/SENTINEL-branch", "/SENTINEL/record/path"
	r.FailureOutput, r.PublishNote, r.RecordNote, r.Published = "SENTINEL-output", "SENTINEL-publish", "SENTINEL-record", false
	r.ReleaseError, r.FailedTests = "SENTINEL-release https://example.com/x", []string{"SENTINEL-test"}
	r.Confirmed = []findings.Confirmed{{}}
	r.Confirmed[0].Title = "SENTINEL-finding"
	r.Ran, r.NotRun = false, "SENTINEL-notrun /SENTINEL/path"
	if c := marker.Comment(r); strings.Contains(c, "SENTINEL") || !strings.Contains(c, "Review: not run:") {
		t.Errorf("a not-run reason reached the comment:\n%s", c)
	}
	r.Ran, r.NotRun = true, ""
	comment := marker.Comment(r)
	if strings.Contains(comment, "SENTINEL") || strings.Contains(comment, "http") {
		t.Errorf("private text in the comment:\n%s", comment)
	}
	if strings.Count(comment, "\n- ") != 2 || !strings.HasPrefix(comment, "**Review: no findings written") {
		t.Errorf("headline or notes: %s", comment)
	}
}

// Claim 5: a failed post is said, and is not an error the caller must act on.
func TestFailedPostIsSaid(t *testing.T) {
	pr := &fakePR{postErr: errors.New("403 forbidden")}
	posted, note := marker.Post(context.Background(), pr, 7, write(t, ranResult()))
	if posted || !strings.Contains(note, "not posted on PR #7") || !strings.Contains(note, "403") {
		t.Errorf("posted %v, note %q", posted, note)
	}
}

// Claim 6: the cost marker counts billed money: a subscription run's marker names its route and holds the pod's cost
// only (the model's figure there is an estimate); a paid run's holds the model's too.
func TestTheMarkerOfASubscriptionRunCountsNoModelMoney(t *testing.T) {
	fields := func(route string) map[string]any {
		r := ranResult()
		r.ModelRoute = route
		c := marker.Comment(r)
		var f map[string]any
		prefix := "<!-- " + marker.Name + ": "
		start := strings.Index(c, prefix) + len(prefix)
		if err := json.Unmarshal([]byte(c[start:strings.LastIndex(c, " -->")]), &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := fields("subscription"); f["route"] != "subscription" || f["model_usd"] != 0.0 || f["cost_usd"] != 0.31 {
		t.Errorf("a subscription marker: %v", f)
	}
	if f := fields("paid"); f["route"] != "paid" || f["model_usd"] != 0.9 {
		t.Errorf("a paid marker: %v", f)
	}
}

var answering = prmarker.Answering{Name: "example-catching", Service: "answering-app[bot]", Sessions: []string{"session-app[bot]"}}

func comment(id int64, login, body string) githubapp.Comment {
	return githubapp.Comment{ID: id, Login: login, Body: body, CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
}

// Claims 3, 8 and 9: a request counts only from a session's login, with its marker last and a full head; a note counts
// only from the service; a later request for a head is its own; a "not run" note that names a request answers only that
// one, and one that names none (an older note) answers every request of the head.
func TestRequestsCountOnlyFromTheSessionsAndAreAnsweredOnlyByTheServicesNotes(t *testing.T) {
	request := marker.RequestText("demo-plan", head)
	comments := []githubapp.Comment{
		comment(1, "person", request),
		comment(2, "answering-app[bot]", request),
		comment(3, "session-app[bot]", request+"\nmore"),
		comment(4, "session-app[bot]", strings.Replace(request, head, head[:12], 1)),
		comment(5, "session-app[bot]", request), // the first real request
		comment(6, "session-app[bot]", marker.StartedText(head)),
		comment(7, "person", marker.NotRunText(head, "x")),
		comment(8, "session-app[bot]", request), // a second, after the started note of a session (not counted)
		comment(9, "answering-app[bot]", marker.NotRunFor(head, "the second expired", 8)),
		comment(10, "session-app[bot]", request),
	}
	var got []string
	for _, r := range answering.Requests(comments) {
		got = append(got, fmt.Sprintf("%d:%v/%v", r.ID, r.Started, r.Answered))
	}
	if want := "[5:false/false 8:false/true 10:false/false]"; fmt.Sprint(got) != want {
		t.Errorf("requests %v, want %v", got, want)
	}
	older := append(comments, comment(11, "answering-app[bot]", marker.NotRunText(head, "an older note")))
	if r := answering.Requests(older); !r[0].Answered || !r[1].Answered || !r[2].Answered {
		t.Errorf("a note with no request left %v unanswered", r)
	}
	started := append(comments, comment(11, "answering-app[bot]", marker.StartedText(head)), comment(12, "answering-app[bot]", markerLine(head)))
	if r := answering.Requests(started); !r[0].Started || !r[0].Answered || r[0].Plan != "demo-plan" || !answering.Started(started, head) || !answering.HasResult(started, head) {
		t.Errorf("a started note and a result: %+v", r[0])
	}
}

// The "not run" text is as it was for a note with no request, and gains the request's id otherwise; `review ask` reads both.
func TestANotRunNoteNamesItsRequestAndAskReadsOldAndNew(t *testing.T) {
	if got, want := marker.NotRunText(head, "not started within 30 minutes"), "**Review: not run: not started within 30 minutes**\n\n<!-- example-catching-notrun: {\"head\":\""+head+"\",\"reason\":\"not started within 30 minutes\"} -->"; got != want {
		t.Errorf("the old text changed:\n%s", got)
	}
	named := marker.NotRunFor(head, "the branch has moved to abc1234", 42)
	if !strings.HasSuffix(named, `{"head":"`+head+`","reason":"the branch has moved to abc1234","request":42} -->`) {
		t.Errorf("the named text: %s", named)
	}
	comments := []githubapp.Comment{comment(1, "answering-app[bot]", named)}
	for request, want := range map[int64]bool{0: true, 42: true, 41: false} {
		if got := marker.AnsweredRequest(comments, head, request).NotRun; got != want {
			t.Errorf("request %d: answered %v, want %v", request, got, want)
		}
	}
	if a := marker.Answered([]githubapp.Comment{comment(1, "answering-app[bot]", marker.NotRunText(head, "old"))}, head); !a.NotRun || a.Reason != "old" {
		t.Errorf("an old note: %+v", a)
	}
}

// Claim 3 and 6: the marker names the harness the result names (PI when an older result names none); a run that stopped
// for a spend it could not count says its fixed opening in the headline and nothing after it, and a run that ran says a
// note for the pass that was stopped.
func TestTheMarkerNamesTheHarnessAndSaysAStopForAnUncountedSpend(t *testing.T) {
	harnessOf := func(c string) any {
		var f map[string]any
		start := strings.Index(c, "<!-- example-catching: ") + len("<!-- example-catching: ")
		if err := json.Unmarshal([]byte(c[start:strings.LastIndex(c, " -->")]), &f); err != nil {
			t.Fatal(err)
		}
		return f["harness"]
	}
	r := ranResult()
	if got := harnessOf(marker.Comment(r)); got != "pi" {
		t.Errorf("a result with no harness named %v, want pi", got)
	}
	r.Harness = "opencode"
	if got := harnessOf(marker.Comment(r)); got != "opencode" {
		t.Errorf("harness %v, want opencode", got)
	}
	r.Ran, r.NotRun = false, "the model spend cap could not be applied (the model has no price); the writer pass was stopped SENTINEL"
	if c := marker.Comment(r); !strings.HasPrefix(c, "**Review: not run: the model spend cap could not be applied (the model has no price)**") || strings.Contains(c, "SENTINEL") {
		t.Errorf("headline of a stop: %s", c)
	}
	r = ranResult()
	r.ModelSpend.NoCap, r.ModelSpend.NoCapPass = "the model spend cap could not be applied (no step was read)", "triage"
	if c := marker.Comment(r); !strings.Contains(c, "\n- Cut short: the model spend cap could not be applied (no step was read): the triage pass was stopped") {
		t.Errorf("no note for a triage stop: %s", c)
	}
}
