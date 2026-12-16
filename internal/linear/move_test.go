package linear

import (
	"strings"
	"testing"
)

// xyzTeam is the target team: no "In Review", a "Refining" label and no "Needs Owner".
const xyzTeam = `{"data":{"teams":{"nodes":[{"id":"t2","key":"XYZ","name":"Other team",
 "states":{"nodes":[{"id":"x1","name":"Backlog","type":"backlog"},{"id":"x2","name":"Todo","type":"unstarted"},
  {"id":"x4","name":"Doing","type":"started"},{"id":"x6","name":"Done","type":"completed"}]},
 "labels":{"nodes":[{"id":"xl1","name":"Refining"}]}}]}}}`

// moveFake answers the move's queries. The issue ABC-1 (In Review; team labels refining and Needs Owner, workspace
// label bug) has two sub-issues: ABC-2, which Linear moves with it (as XYZ-8, keeping refining), and ABC-3 (Todo,
// label Needs Owner), which it leaves for the client. state is ABC-1's status type, to test a status with no match.
func moveFake(t *testing.T, stateName, stateType string) *fakeServer {
	t.Helper()
	moved := map[string]string{"i1": "XYZ-7", "i3": "XYZ-9"}
	return newFake(t, func(r request) (int, string) {
		has := func(s string) bool { return strings.Contains(r.query, s) }
		switch {
		case has("teams(first: 1"):
			switch r.vars.Get("key") {
			case "XYZ", "xyz":
				return 200, xyzTeam
			case "ABC":
				return 200, teamReply
			}
			return 200, `{"data":{"teams":{"nodes":[]}}}`
		case has("issueUpdate("):
			id := r.vars.Get("id").(string)
			return 200, `{"data":{"issueUpdate":{"success":true,"issue":{"identifier":"` + moved[id] +
				`","team":{"key":"XYZ"},"state":{"name":"Todo"}}}}}`
		case has("children(first: 100) { nodes {\n  id identifier team { key } state"):
			return 200, `{"data":{"issue":{"children":{"nodes":[
			 {"id":"i2","identifier":"XYZ-8","team":{"key":"XYZ"},"state":{"name":"Todo"},"labels":{"nodes":[{"name":"Refining"}]}},
			 {"id":"i3","identifier":"ABC-3","team":{"key":"ABC"},"state":{"name":"Todo"},"labels":{"nodes":[]}}]}}}}`
		case has("children(first: 100)"):
			return 200, `{"data":{"issue":{"id":"i1","identifier":"ABC-1","team":{"id":"t1","key":"ABC"},
			 "state":{"name":"` + stateName + `","type":"` + stateType + `"},
			 "labels":{"nodes":[{"id":"l1","name":"refining","team":{"id":"t1"}},{"id":"l2","name":"Needs Owner","team":{"id":"t1"}},
			  {"id":"w1","name":"bug","team":null}]},
			 "children":{"nodes":[
			  {"id":"i2","identifier":"ABC-2","team":{"id":"t1","key":"ABC"},"state":{"name":"Todo","type":"unstarted"},
			   "labels":{"nodes":[{"id":"l1","name":"refining","team":{"id":"t1"}}]}},
			  {"id":"i3","identifier":"ABC-3","team":{"id":"t1","key":"ABC"},"state":{"name":"Todo","type":"unstarted"},
			   "labels":{"nodes":[{"id":"l2","name":"Needs Owner","team":{"id":"t1"}}]}}]}}}}`
		}
		return 200, noData
	})
}

func (f *fakeServer) updates() []string {
	var out []string
	for _, r := range f.requests() {
		if strings.Contains(r.query, "issueUpdate(") {
			out = append(out, oneLine(Encode(r.vars)))
		}
	}
	return out
}

func TestMoveMapsLabelsAndStatusAndMovesTheSubIssuesLinearLeft(t *testing.T) {
	isolate(t)
	f := moveFake(t, "In Review", "started")
	got, err := testClient(f, StandInLogin).Move("ABC-1", "xyz")
	if err != nil {
		t.Fatal(err)
	}
	want := `ABC-1 is now XYZ-7
  labels dropped (not in XYZ): Needs Owner
  status 'In Review' is not in XYZ: now 'Doing'
ABC-2 is now XYZ-8
ABC-3 is now XYZ-9
  labels dropped (not in XYZ): Needs Owner`
	if got.Text != want {
		t.Errorf("text:\n%s\nwant:\n%s", got.Text, want)
	}
	up := f.updates()
	if len(up) != 2 {
		t.Fatalf("%d updates, want the issue and ABC-3: %v", len(up), up)
	}
	// The team label with a namesake moves to it, the workspace label stays, the other is dropped.
	for _, piece := range []string{`"id": "i1"`, `"teamId": "t2"`, `"stateId": "x4"`, `"labelIds": [ "xl1", "w1" ]`} {
		if !strings.Contains(up[0], piece) {
			t.Errorf("issue update %s lacks %s", up[0], piece)
		}
	}
	for _, piece := range []string{`"id": "i3"`, `"stateId": "x2"`, `"labelIds": []`} {
		if !strings.Contains(up[1], piece) {
			t.Errorf("sub-issue update %s lacks %s", up[1], piece)
		}
	}
	data := Encode(got.Data)
	for _, piece := range []string{`"identifier": "XYZ-7"`, `"statusKept": false`, `"droppedLabels": [ "Needs Owner" ]`, `"from": "ABC-3"`} {
		if !strings.Contains(oneLine(data), piece) {
			t.Errorf("--json %s lacks %s", oneLine(data), piece)
		}
	}
}

func TestMoveKeepsAStatusOfTheSameName(t *testing.T) {
	isolate(t)
	f := moveFake(t, "Todo", "unstarted")
	got, err := testClient(f, StandInLogin).Move("ABC-1", "XYZ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Text, "status") {
		t.Errorf("text %q tells of a status change", got.Text)
	}
	if up := f.updates(); !strings.Contains(up[0], `"stateId": "x2"`) {
		t.Errorf("issue update %s does not keep Todo", up[0])
	}
}

func TestMoveRefusalsWriteNothing(t *testing.T) {
	cases := []struct{ name, state, kind, team, err string }{
		{"a status with no name or type match", "Triage", "triage", "XYZ",
			"ABC-1: team XYZ has no status named 'Triage' nor any of its type (triage); nothing was moved"},
		{"the issue's own team", "Todo", "unstarted", "abc", "ABC-1 is already in team abc"},
		{"an unknown team", "Todo", "unstarted", "NOPE", "unknown team key: NOPE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			f := moveFake(t, c.state, c.kind)
			_, err := testClient(f, StandInLogin).Move("ABC-1", c.team)
			if err == nil || err.Error() != c.err {
				t.Errorf("error %v, want %q", err, c.err)
			}
			if f.wrote() {
				t.Error("a refused move wrote to Linear")
			}
		})
	}
}
