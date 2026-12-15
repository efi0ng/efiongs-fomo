package linear

import (
	"strings"
	"testing"
)

const teamReply = `{"data":{"teams":{"nodes":[{"id":"t1","key":"ABC","name":"Alpha team",
 "states":{"nodes":[{"id":"s1","name":"Backlog","type":"backlog"},{"id":"s2","name":"Todo","type":"unstarted"},
  {"id":"s3","name":"Refined","type":"unstarted"},{"id":"s4","name":"In Progress","type":"started"},
  {"id":"s5","name":"In Review","type":"started"},{"id":"s6","name":"Done","type":"completed"},
  {"id":"s7","name":"Canceled","type":"canceled"}]},
 "labels":{"nodes":[{"id":"l1","name":"refining"},{"id":"l2","name":"Needs Owner"}]}}]}}}`

func readFake(t *testing.T, issue string) *fakeServer {
	t.Helper()
	return newFake(t, func(r request) (int, string) {
		switch {
		case strings.Contains(r.query, "teams(first: 1"):
			return 200, teamReply
		case strings.Contains(r.query, "issueLabels"):
			return 200, `{"data":{"issueLabels":{"nodes":[{"name":"escaped"}]}}}`
		case strings.Contains(r.query, "issue(id:"):
			return 200, issue
		case strings.Contains(r.query, "projects(first"):
			return 200, `{"data":{"projects":{"nodes":[{"id":"p1","name":"Port"},{"id":"p2","name":"Other"}]}}}`
		case strings.Contains(r.query, "projectMilestones"):
			return 200, `{"data":{"project":{"projectMilestones":{"nodes":[
			 {"id":"m2","name":"Second","sortOrder":2000.5,"progress":0.125},
			 {"id":"m1","name":"Café first","sortOrder":1000,"progress":0.5},
			 {"id":"m3","name":"Third","sortOrder":3000,"progress":null}]}}}}`
		}
		return 500, ""
	})
}

func TestTeamAndCheckSetup(t *testing.T) {
	isolate(t)
	c := testClient(readFake(t, ""), StandInLogin)
	team, err := c.Team("ABC")
	if err != nil {
		t.Fatal(err)
	}
	want := "Team ABC: Alpha team\nStatuses:\n  Backlog (backlog)\n  Todo (unstarted)\n  Refined (unstarted)\n  In Progress (started)\n" +
		"  In Review (started)\n  Done (completed)\n  Canceled (canceled)\nLabels:\n  refining\n  Needs Owner"
	if got := FormatTeam(team); got != want {
		t.Errorf("team text:\n%s", got)
	}
	setup, err := c.CheckSetup("ABC", "")
	if err != nil {
		t.Fatal(err)
	}
	want = "Team ABC: login works; statuses present: Backlog, Todo, Refined, In Progress, In Review, Done, Canceled; " +
		"labels present: refining, needs owner, escaped"
	if got := FormatCheckSetup(setup); got != want {
		t.Errorf("setup text: %s", got)
	}
	if _, err := c.CheckSetup("ABC", "catalog"); err == nil || err.Error() != "team ABC is missing: label catalog" {
		t.Errorf("error %v", err)
	}
}

func TestShowFormatsAnIssueWithSubIssuesInAppOrder(t *testing.T) {
	isolate(t)
	issue := `{"data":{"issue":{"id":"i1","identifier":"ABC-1","title":"Café","description":"Body","url":"https://x/ABC-1",
	 "priority":2,"priorityLabel":"High","state":{"name":"Todo"},"team":{"key":"ABC"},"labels":{"nodes":[{"name":"a"},{"name":"b"}]},
	 "parent":{"identifier":"ABC-0"},"delegate":null,"project":{"name":"Port"},"projectMilestone":null,
	 "relations":{"nodes":[{"type":"blocks","relatedIssue":{"identifier":"ABC-5"}}]},
	 "inverseRelations":{"nodes":[{"type":"duplicate","issue":{"identifier":"ABC-6"}}]},
	 "attachments":{"nodes":[{"title":"Doc","url":"https://d"}]},
	 "children":{"nodes":[
	  {"identifier":"ABC-12","title":"none","priority":0,"prioritySortOrder":1,"state":{"name":"Done","type":"completed"}},
	  {"identifier":"ABC-11","title":"low","priority":4,"prioritySortOrder":5,"state":{"name":"Todo","type":"unstarted"}},
	  {"identifier":"ABC-10","title":"urgent","priority":1,"prioritySortOrder":9,"state":{"name":"Todo","type":"unstarted"}}]},
	 "comments":{"nodes":[{"body":"Hi","createdAt":"2026-01-01T00:00:00Z","user":{"name":"Eva"}},
	  {"body":"Bot","createdAt":"2026-01-02T00:00:00Z","user":null}]}}}}`
	c := testClient(readFake(t, issue), StandInLogin)
	got, err := c.Show("ABC-1")
	if err != nil {
		t.Fatal(err)
	}
	want := "ABC-1  [Todo]  Café  (a, b)\nhttps://x/ABC-1\nPriority: High\nParent: ABC-0\nProject: Port\n\nBody\n\n" +
		"Sub-issues:\n  ABC-10  [Todo]  urgent\n  ABC-11  [Todo]  low\n  ABC-12  [Done]  none\n\n" +
		"Relations:\n  blocks ABC-5\n  duplicated by ABC-6\n\nAttachments:\n  Doc  https://d\n\n" +
		"Comments:\n  2026-01-01T00:00:00Z  Eva: Hi\n  2026-01-02T00:00:00Z  unknown: Bot"
	if text := FormatIssue(got); text != want {
		t.Errorf("issue text:\n%s", text)
	}
	if !strings.Contains(Encode(got), `"title": "Caf\u00e9"`) || strings.Index(Encode(got), `"id"`) > strings.Index(Encode(got), `"identifier"`) {
		t.Errorf("json:\n%s", Encode(got))
	}
	if _, err := testClient(readFake(t, `{"data":{"issue":null}}`), StandInLogin).Show("ABC-9"); err == nil || err.Error() != "unknown issue: ABC-9" {
		t.Errorf("error %v", err)
	}
}

func TestMilestones(t *testing.T) {
	isolate(t)
	c := testClient(readFake(t, ""), StandInLogin)
	got, err := c.Milestones("port")
	if err != nil {
		t.Fatal(err)
	}
	// Ordered by sortOrder; 12.5% rounds to 12 (half to even, as Python's round does); no progress is 0%.
	if text := FormatMilestones(got); text != "Café first  50%\nSecond  12%\nThird  0%" {
		t.Errorf("text %q", text)
	}
	if _, err := c.Milestones("nope"); err == nil || err.Error() != "unknown project 'nope' (known: Port, Other)" {
		t.Errorf("error %v", err)
	}
	if FormatMilestones(nil) != "(no milestones)" {
		t.Error("an empty list reads (no milestones)")
	}
}
