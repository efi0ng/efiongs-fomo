package linear

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	noData      = `{"data":{"ok":true}}`
	projectList = `{"data":{"projects":{"nodes":[{"id":"p1","name":"Port"},{"id":"p2","name":"Other"}]}}}`
	milestones  = `{"data":{"project":{"projectMilestones":{"nodes":[
	  {"id":"m1","name":"First","sortOrder":1000,"progress":0},{"id":"m2","name":"Second","sortOrder":2000.5,"progress":0}]}}}}`
	family = `{"data":{"issue":{"identifier":"ABC-1","project":{"id":"p2","name":"Other"},"projectMilestone":{"name":"First"},
	 "children":{"nodes":[{"identifier":"ABC-2","project":{"id":"p1"},"projectMilestone":null}]}}}}`
)

// writeFake is a stand-in Linear that answers every query the write commands make and echoes what a mutation set.
func writeFake(t *testing.T) *fakeServer {
	t.Helper()
	var f *fakeServer
	f = newFake(t, func(r request) (int, string) {
		in := asObject(r.vars.Get("input"))
		has := func(s string) bool { return strings.Contains(r.query, s) }
		switch {
		case r.method == "PUT":
			return 200, ""
		case has("teams(first: 1"):
			if r.vars.Get("key") != "ABC" {
				return 200, `{"data":{"teams":{"nodes":[]}}}`
			}
			return 200, teamReply
		case has("issue(id: $id) { id team"):
			return 200, `{"data":{"issue":{"id":"i1","team":{"key":"ABC"}}}}`
		case has("issueUpdate("):
			state, assignee, delegate, title := "Todo", "null", "null", "T"
			if in.Get("stateId") == "s6" {
				state = "Done"
			}
			if truthy(in.Get("assigneeId")) {
				assignee = `{"name":"Ann"}`
			}
			if truthy(in.Get("delegateId")) {
				delegate = `{"name":"Bot"}`
			}
			if s, ok := in.Get("title").(string); ok {
				title = s
			}
			return 200, `{"data":{"issueUpdate":{"success":true,"issue":{"identifier":"` + r.vars.Get("id").(string) + `","title":"` + title +
				`","state":{"name":"` + state + `"},"assignee":` + assignee + `,"delegate":` + delegate + `}}}}`
		case has("issue(id: $id) { identifier description }"):
			return 200, `{"data":{"issue":{"identifier":"ABC-1","description":"Plan slug: old\n\nbody"}}}`
		case has("children { nodes { identifier title priority"):
			return 200, `{"data":{"issue":{"children":{"nodes":[
			 {"identifier":"ABC-4","title":"d","priority":0,"prioritySortOrder":1,"state":{"name":"Todo","type":"unstarted"}},
			 {"identifier":"ABC-3","title":"c","priority":2,"prioritySortOrder":1,"state":{"name":"Done","type":"completed"}},
			 {"identifier":"ABC-2","title":"b","priority":2,"prioritySortOrder":2,"state":{"name":"Todo","type":"unstarted"}},
			 {"identifier":"ABC-5","title":"e","priority":1,"prioritySortOrder":9,"state":{"name":"Todo","type":"unstarted"}},
			 {"identifier":"ABC-6","title":"f","priority":1,"prioritySortOrder":1,"state":{"name":"Duplicate","type":"duplicate"}}]}}}}`
		case has("children(first: 100)"):
			return 200, family
		case has("issue(id: $id) { project { id name } projectMilestone"):
			return 200, `{"data":{"issue":{"project":{"id":"p1","name":"Port"},"projectMilestone":{"id":"m1","name":"First"}}}}`
		case has("includeArchived"):
			return 200, `{"data":{"projects":{"nodes":[{"name":"Other","url":"u","archivedAt":null}],"pageInfo":{"hasNextPage":false}}}}`
		case has("projects(first"):
			return 200, projectList
		case has("projectMilestones"):
			return 200, milestones
		case has("viewer"):
			return 200, `{"data":{"viewer":{"id":"u-me","name":"Me"}}}`
		case has("users(first"):
			return 200, `{"data":{"users":{"nodes":[{"id":"u1","name":"Ann Lee","displayName":"ann","email":"ann@x.test","active":true},
			 {"id":"u2","name":"Old Ann","displayName":"oann","email":"o@x.test","active":false}]}}}`
		case has("fileUpload("):
			return 200, `{"data":{"fileUpload":{"success":true,"uploadFile":{"uploadUrl":"` + f.URL + `/put","assetUrl":"https://assets.test/a.txt",
			 "headers":[{"key":"x-amz-meta","value":"v"}]}}}}`
		case has("attachmentCreate("):
			return 200, `{"data":{"attachmentCreate":{"success":true,"attachment":{"id":"a1","title":"` + in.Get("title").(string) +
				`","url":"` + in.Get("url").(string) + `"}}}}`
		case has("attachments { nodes"):
			return 200, `{"data":{"issue":{"attachments":{"nodes":[{"id":"a1","title":"Doc","url":"https://x.test/d"}]}}}}`
		case has("attachmentDelete"):
			return 200, `{"data":{"attachmentDelete":{"success":true}}}`
		case has("issueCreate("):
			return 200, `{"data":{"issueCreate":{"success":true,"issue":{"identifier":"ABC-9","title":"` + in.Get("title").(string) + `","url":"https://l.test/ABC-9"}}}}`
		case has("issueLabelCreate("):
			return 200, `{"data":{"issueLabelCreate":{"success":true,"issueLabel":{"id":"l9","name":"` + in.Get("name").(string) + `"}}}}`
		case has("projectCreate("):
			return 200, `{"data":{"projectCreate":{"success":true,"project":{"id":"p9","name":"` + in.Get("name").(string) + `","url":"https://l.test/p9"}}}}`
		case has("projectMilestoneCreate(") || has("projectMilestoneUpdate("):
			return 200, `{"data":{"projectMilestoneCreate":{"projectMilestone":{"id":"m9","name":"` + in.Get("name").(string) + `"}},
			 "projectMilestoneUpdate":{"projectMilestone":{"id":"m9","name":"` + in.Get("name").(string) + `"}}}}`
		}
		return 200, noData
	})
	return f
}

// mutation is the input of the last request, as the server saw it.
func (f *fakeServer) lastInput() string {
	seen := f.requests()
	return Encode(seen[len(seen)-1].vars)
}

func (f *fakeServer) wrote() bool {
	for _, r := range f.requests() {
		if strings.HasPrefix(strings.TrimSpace(r.query), "mutation") || r.method == "PUT" {
			return true
		}
	}
	return false
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func ptr(s string) *string { return &s }

func TestEachWriteCommandSendsItsRequestAndPrintsItsLine(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	env := NewEnv([]string{"LINEAR_OWNER=ann"}, dir, dir)
	rows := []struct {
		name string
		run  func(c *Client) (*Result, error)
		text string
		sent string // a piece of the last request's variables
	}{
		{"create", func(c *Client) (*Result, error) {
			return c.Create(CreateOptions{Team: "ABC", Title: "New", Labels: []string{"REFINING"}, Status: "done", Priority: "High",
				Assignee: "me"}, env)
		}, "Created ABC-9  New\nhttps://l.test/ABC-9", `"priority": 2`},
		{"status", func(c *Client) (*Result, error) { return c.SetStatus("ABC-1", "done", false) },
			"ABC-1 is now Done", `"stateId": "s6"`},
		{"priority", func(c *Client) (*Result, error) { return c.SetPriority("ABC-1", "Urgent") },
			"ABC-1 priority is now urgent", `"priority": 1`},
		{"slug", func(c *Client) (*Result, error) { return c.SetSlug("ABC-1", "new-plan") },
			"ABC-1 plan slug is now new-plan", `"description": "Plan slug: new-plan\n\nbody"`},
		{"edit", func(c *Client) (*Result, error) { return c.Edit("ABC-1", ptr("Better"), nil, nil) },
			"ABC-1  Better", `"title": "Better"`},
		{"assign owner", func(c *Client) (*Result, error) { return c.Assign("ABC-1", "owner", env) },
			"ABC-1 is assigned to Ann", `"assigneeId": "u1"`},
		{"unassign", func(c *Client) (*Result, error) { return c.Unassign("ABC-1") },
			"ABC-1 is assigned to nobody", `"assigneeId": null`},
		{"delegate me", func(c *Client) (*Result, error) { return c.Delegate("ABC-1", "me", env) },
			"ABC-1 is delegated to Bot", `"delegateId": "u-me"`},
		{"undelegate", func(c *Client) (*Result, error) { return c.Undelegate("ABC-1") },
			"ABC-1 has no delegate", `"delegateId": null`},
		{"comment", func(c *Client) (*Result, error) { return c.Comment("ABC-1", ptr("hello"), nil) },
			"Commented on ABC-1", `"body": "hello"`},
		{"label-add", func(c *Client) (*Result, error) { return c.LabelAdd("ABC-1", "needs owner") },
			"Label 'Needs Owner' added to ABC-1", `"labelId": "l2"`},
		{"label-remove", func(c *Client) (*Result, error) { return c.LabelRemove("ABC-1", "refining") },
			"Label 'refining' removed from ABC-1", `"labelId": "l1"`},
		{"label-create", func(c *Client) (*Result, error) { return c.LabelCreate("ABC", "New one", "#e5484d") },
			"Created label 'New one' in team ABC", `"color": "#e5484d"`},
		{"link", func(c *Client) (*Result, error) { return c.Link("ABC-1", "https://x.test/d", "Doc") },
			"Linked 'Doc' to ABC-1\nhttps://x.test/d", `"url": "https://x.test/d"`},
		{"unlink", func(c *Client) (*Result, error) { return c.Unlink("ABC-1", "https://x.test/d") },
			"Removed 'Doc' from ABC-1\nhttps://x.test/d", `"id": "a1"`},
		{"project drops a milestone", func(c *Client) (*Result, error) { return c.SetProject("ABC-1", "port") },
			"ABC-1 is in project Port (milestone 'First' dropped)\nABC-2 is in project Port", `"projectId": "p1"`},
		{"milestone", func(c *Client) (*Result, error) { return c.SetMilestone("ABC-1", "second", false) },
			"ABC-1 is in milestone 'Second'\nABC-2 is in milestone 'Second'", `"projectMilestoneId": "m2"`},
		{"milestone --clear", func(c *Client) (*Result, error) { return c.SetMilestone("ABC-1", "", true) },
			"ABC-1 has no milestone\nABC-2 has no milestone", `"projectMilestoneId": null`},
		{"milestone-create goes last", func(c *Client) (*Result, error) { return c.MilestoneCreate("port", "Third", "", "2026-12-31") },
			"Created milestone 'Third' in project Port", `"sortOrder": 3000.5`},
		{"milestone-rename", func(c *Client) (*Result, error) { return c.MilestoneRename("Port", "first", "Alpha") },
			"Renamed milestone 'First' to 'Alpha'", `"name": "Alpha"`},
		{"relate", func(c *Client) (*Result, error) { return c.Relate("ABC-1", "ABC-2", "duplicate") },
			"ABC-1 duplicates ABC-2", `"relatedIssueId": "ABC-2"`},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			f := writeFake(t)
			got, err := row.run(testClient(f, StandInLogin))
			if err != nil {
				t.Fatal(err)
			}
			if got.Text != row.text {
				t.Errorf("text %q, want %q", got.Text, row.text)
			}
			if sent := f.lastInput(); !strings.Contains(sent, row.sent) {
				t.Errorf("last request %s lacks %s", oneLine(sent), row.sent)
			}
		})
	}
}

func TestAttachUploadsToTheSignedAddressWithoutTheLogin(t *testing.T) {
	isolate(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(path, []byte("hi"), 0o600)
	f := writeFake(t)
	got, err := testClient(f, StandInLogin).Attach("ABC-1", path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Attached 'notes.txt' to ABC-1\nhttps://assets.test/a.txt" {
		t.Errorf("text %q", got.Text)
	}
	for _, r := range f.requests() {
		if r.method == "PUT" && (r.auth != "" || r.ctype != "text/plain" || string(r.body) != "hi") {
			t.Errorf("upload carried auth %q, type %q, body %q", r.auth, r.ctype, r.body)
		}
	}
	if !strings.Contains(Encode(f.requests()[0].vars), `"size": 2`) {
		t.Error("the upload slot was asked for another size")
	}
}

func TestFileOptionsDropTheBOMAndRefuseBadFilesWithNothingSent(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	write := func(name string, data []byte) *string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, data, 0o600)
		return &p
	}
	good := write("good.md", []byte("\xef\xbb\xbfcaf\u00e9 text\n"))
	missing, empty := ptr(filepath.Join(dir, "none.md")), write("empty.md", nil)
	bomOnly, bad := write("bom.md", []byte("\xef\xbb\xbf")), write("bad.md", []byte("a\xffb"))
	for name, want := range map[string]string{"missing": "cannot read " + *missing + ": No such file or directory",
		"empty": "cannot read " + *empty + ": empty", "bom only": "cannot read " + *bomOnly + ": empty",
		"not utf-8": "cannot read " + *bad + ": not UTF-8 text"} {
		file := map[string]*string{"missing": missing, "empty": empty, "bom only": bomOnly, "not utf-8": bad}[name]
		for cmd, run := range map[string]func(*Client) error{
			"create": func(c *Client) error {
				_, err := c.Create(CreateOptions{Team: "ABC", Title: "T", DescriptionFile: file}, nil)
				return err
			},
			"edit":    func(c *Client) error { _, err := c.Edit("ABC-1", nil, nil, file); return err },
			"comment": func(c *Client) error { _, err := c.Comment("ABC-1", nil, file); return err },
		} {
			f := writeFake(t)
			if err := run(testClient(f, StandInLogin)); err == nil || err.Error() != want {
				t.Errorf("%s with %s file: %v, want %q", cmd, name, err, want)
			}
			if n := len(f.requests()); n != 0 {
				t.Errorf("%s with %s file sent %d requests", cmd, name, n)
			}
		}
	}
	f := writeFake(t)
	c := testClient(f, StandInLogin)
	if _, err := c.Edit("ABC-1", nil, nil, good); err != nil {
		t.Fatal(err)
	}
	if got := f.lastInput(); !strings.Contains(got, `"description": "caf\u00e9 text\n"`) {
		t.Errorf("description sent %s", got)
	}
	for _, run := range []func() error{
		func() error { _, err := c.Edit("ABC-1", nil, ptr("x"), good); return err },
		func() error { _, err := c.Comment("ABC-1", ptr("x"), good); return err },
	} {
		before := len(f.requests())
		if err := run(); err == nil || !strings.Contains(err.Error(), ", not both") || len(f.requests()) != before {
			t.Errorf("both forms: %v", err)
		}
	}
	if _, err := c.Comment("ABC-1", nil, nil); err == nil || err.Error() != "give BODY or --body-file" {
		t.Errorf("no body: %v", err)
	}
	if _, err := c.Edit("ABC-1", nil, nil, nil); err == nil || !strings.HasPrefix(err.Error(), "nothing to change") {
		t.Errorf("no change: %v", err)
	}
}

func TestProjectCreateRefusalsSendNothing(t *testing.T) {
	isolate(t)
	listed := func(nodes string, more bool) string {
		return `{"data":{"projects":{"nodes":[` + nodes + `],"pageInfo":{"hasNextPage":` + map[bool]string{true: "true", false: "false"}[more] + `}}}}`
	}
	long := strings.Repeat("é", SummaryLimit+1)
	cases := []struct {
		name, projects, team, summary, want string
	}{
		{"summary over 255 characters", listed("", false), "ABC", long, "the summary is 256 characters; Linear's limit is 255"},
		{"unknown team", listed("", false), "ZZZ", "", "unknown team key: ZZZ"},
		{"partial project list", listed("", true), "ABC", "", "more than 100 projects: the name check cannot be complete, nothing created"},
		{"case-variant clash", listed(`{"name":"PORT","url":"https://l.test/x","archivedAt":null}`, false), "ABC", "", "project 'PORT' already exists"},
		{"archived clash", listed(`{"name":"Port","url":"https://l.test/old","archivedAt":"2026-01-01"}`, false), "ABC", "",
			"archived project 'Port' exists: https://l.test/old"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, func(r request) (int, string) {
				switch {
				case strings.Contains(r.query, "teams(first: 1"):
					if r.vars.Get("key") != "ABC" {
						return 200, `{"data":{"teams":{"nodes":[]}}}`
					}
					return 200, teamReply
				case strings.Contains(r.query, "includeArchived"):
					return 200, c.projects
				}
				return 200, noData
			})
			_, err := testClient(f, StandInLogin).ProjectCreate("port", []string{c.team}, c.summary)
			if err == nil || err.Error() != c.want {
				t.Errorf("error %v, want %q", err, c.want)
			}
			if f.wrote() {
				t.Error("a project was created")
			}
		})
	}
	f := writeFake(t)
	got, err := testClient(f, StandInLogin).ProjectCreate("Fresh", []string{"ABC"}, "short")
	if err != nil || got.Text != "Created project 'Fresh' in teams ABC\nhttps://l.test/p9" || !strings.Contains(oneLine(f.lastInput()), `"teamIds": [ "t1" ]`) {
		t.Errorf("created: %v %v %s", got, err, oneLine(f.lastInput()))
	}
}

func TestLinkSendsOneAttachmentRequestPerCallAndAddress(t *testing.T) {
	isolate(t)
	f := writeFake(t)
	c := testClient(f, StandInLogin)
	for _, title := range []string{"First title", "Second title"} {
		if _, err := c.Link("ABC-1", "https://x.test/d", title); err != nil {
			t.Fatal(err)
		}
	}
	seen := f.requests()
	if len(seen) != 2 {
		t.Fatalf("%d requests: Linear alone keeps one attachment per address, so nothing else is sent", len(seen))
	}
	a, b := Encode(asObject(seen[0].vars.Get("input"))), Encode(asObject(seen[1].vars.Get("input")))
	if strings.ReplaceAll(a, "First", "Second") != b || !strings.Contains(b, `"url": "https://x.test/d"`) {
		t.Errorf("the calls differ in more than the title:\n%s\n%s", a, b)
	}
}

func TestSubIssueTakesItsParentsProjectAndMilestone(t *testing.T) {
	isolate(t)
	cases := []struct {
		name string
		o    CreateOptions
		want []string // in the request
		not  string   // absent from it
		err  string
	}{
		{"parent's project and milestone", CreateOptions{Parent: "ABC-1"}, []string{`"projectId": "p1"`, `"projectMilestoneId": "m1"`}, "", ""},
		{"another project drops the milestone", CreateOptions{Parent: "ABC-1", Project: "other"}, []string{`"projectId": "p2"`}, "projectMilestoneId", ""},
		{"a milestone of the parent's project", CreateOptions{Parent: "ABC-1", Milestone: "second"}, []string{`"projectMilestoneId": "m2"`}, "", ""},
		{"no parent, no project", CreateOptions{}, nil, "projectId", ""},
		{"a milestone with no project", CreateOptions{Milestone: "First"}, nil, "", "--milestone needs a project: give --project, or a --parent that is in one"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := writeFake(t)
			c.o.Team, c.o.Title = "ABC", "Sub"
			_, err := testClient(f, StandInLogin).Create(c.o, nil)
			if c.err != "" {
				if err == nil || err.Error() != c.err || f.wrote() {
					t.Errorf("error %v, wrote %v", err, f.wrote())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			sent := f.lastInput()
			for _, w := range c.want {
				if !strings.Contains(sent, w) {
					t.Errorf("request lacks %s: %s", w, oneLine(sent))
				}
			}
			if c.not != "" && strings.Contains(sent, c.not) {
				t.Errorf("request has %s: %s", c.not, oneLine(sent))
			}
		})
	}
}

func TestOwnerAndMeResolveAsThePythonClientDid(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	f := writeFake(t)
	c := testClient(f, StandInLogin)
	if id, err := c.ResolveUser("Me", NewEnv(nil, dir, dir)); err != nil || id != "u-me" {
		t.Errorf("me: %q %v", id, err)
	}
	if id, err := c.ResolveUser("owner", NewEnv([]string{"LINEAR_OWNER=ann@x.test"}, dir, dir)); err != nil || id != "u1" {
		t.Errorf("owner: %q %v", id, err)
	}
	_, err := c.ResolveUser("owner", NewEnv(nil, dir, dir))
	want := "LINEAR_OWNER is not set (environment, the files SECRETS_FILES or SETTINGS_FILE names, .env in the current directory, or the Factory's secrets folder)"
	if err == nil || err.Error() != want {
		t.Errorf("unset owner: %v", err)
	}
	if _, err := c.Assign("ABC-1", "nobody-here", NewEnv(nil, dir, dir)); err == nil || err.Error() != "unknown user 'nobody-here'" || f.wrote() {
		t.Errorf("unknown user: %v", err)
	}
}

func TestAnUnknownStatusOrPriorityChangesNothing(t *testing.T) {
	isolate(t)
	f := writeFake(t)
	c := testClient(f, StandInLogin)
	_, err := c.SetStatus("ABC-1", "Nope", true)
	if err == nil || err.Error() != "unknown status 'Nope' (known: Backlog, Todo, Refined, In Progress, In Review, Done, Canceled)" {
		t.Errorf("status: %v", err)
	}
	if _, err := c.SetPriority("ABC-1", "huge"); err == nil || err.Error() != "unknown priority 'huge' (known: none, urgent, high, medium, low)" {
		t.Errorf("priority: %v", err)
	}
	if f.wrote() {
		t.Error("something was written")
	}
}

func TestStatusWithStepsMovesOpenStepsInAppOrderThenTheIssue(t *testing.T) {
	isolate(t)
	f := writeFake(t)
	got, err := testClient(f, StandInLogin).SetStatus("ABC-1", "Done", true)
	if err != nil {
		t.Fatal(err)
	}
	// The Done step ABC-3 and the Duplicate step ABC-6 stay; the rest go Urgent first, then by the drag order, then No priority.
	want := "ABC-5 is now Done\nABC-2 is now Done\nABC-4 is now Done\nABC-1 is now Done"
	if got.Text != want {
		t.Errorf("text:\n%s", got.Text)
	}
	if list, ok := got.Data.([]any); !ok || len(list) != 4 {
		t.Errorf("--json data %T", got.Data)
	}
}

func TestWithSlugReplacesOrAddsTheFirstLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "Plan slug: s",
		"Plan slug: old":           "Plan slug: s",
		"Plan slug: old\n\nbody\n": "Plan slug: s\n\nbody",
		"body\nPlan slug: later":   "Plan slug: s\n\nbody\nPlan slug: later",
		"\n\nPlan slug: x\n\nbody": "Plan slug: s\n\nPlan slug: x\n\nbody",
	} {
		if got := withSlug(in, "s"); got != want {
			t.Errorf("withSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
