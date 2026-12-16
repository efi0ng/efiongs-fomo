package linear

import (
	"strings"
	"sync"
	"testing"
)

// xyzTeam is the target team: no "In Review", two started statuses listed out of workflow order, a "Refining" label
// and no "Needs Owner".
const xyzTeam = `{"data":{"teams":{"nodes":[{"id":"t2","key":"XYZ",
 "states":{"nodes":[{"id":"x1","name":"Backlog","type":"backlog","position":0},
  {"id":"x2","name":"Todo","type":"unstarted","position":1},{"id":"x5","name":"Review","type":"started","position":5},
  {"id":"x4","name":"Doing","type":"started","position":2},{"id":"x6","name":"Done","type":"completed","position":6}]},
 "labels":{"nodes":[{"id":"xl1","name":"Refining"}]}}]}}}`

// The tree: ABC-1 (status set by the test; team labels refining and Needs Owner, workspace label bug) has sub-issues
// ABC-2, which Linear moves with it as XYZ-8 (setting Backlog, keeping refining); ABC-3 (Todo, Needs Owner), which it
// leaves, with its own sub-issue ABC-4 (Done); and QQQ-5, of a third team.
var moveIssues = map[string]string{
	"i1": `"id":"i1","identifier":"ABC-1","team":{"id":"t1","key":"ABC"},"state":{"name":"%s","type":"%s"},
	 "labels":{"nodes":[{"id":"l1","name":"refining","team":{"id":"t1"}},{"id":"l2","name":"Needs Owner","team":{"id":"t1"}},
	  {"id":"w1","name":"bug","team":null}]},"children":{"nodes":[{"id":"i2"},{"id":"i3"},{"id":"i5"}]}`,
	"i2": `"id":"i2","identifier":"ABC-2","team":{"id":"t1","key":"ABC"},"state":{"name":"Todo","type":"unstarted"},
	 "labels":{"nodes":[{"id":"l1","name":"refining","team":{"id":"t1"}}]},"children":{"nodes":[]}`,
	"i3": `"id":"i3","identifier":"ABC-3","team":{"id":"t1","key":"ABC"},"state":{"name":"Todo","type":"unstarted"},
	 "labels":{"nodes":[{"id":"l2","name":"Needs Owner","team":{"id":"t1"}}]},"children":{"nodes":[{"id":"i4"}]}`,
	"i4": `"id":"i4","identifier":"ABC-4","team":{"id":"t1","key":"ABC"},"state":{"name":"Done","type":"completed"},
	 "labels":{"nodes":[]},"children":{"nodes":[]}`,
	"i5": `"id":"i5","identifier":"QQQ-5","team":{"id":"t3","key":"QQQ"},"state":{"name":"Todo","type":"unstarted"},
	 "labels":{"nodes":[]},"children":{"nodes":[]}`,
}

var newKeys = map[string]string{"i1": "XYZ-7", "i2": "XYZ-8", "i3": "XYZ-9", "i4": "XYZ-10"}

// moveFake answers the move's queries for the tree above. fail is "" or the step that fails for ABC-3: "reread"
// (Linear errors on reading it again) or "write" (Linear answers its move with success false).
func moveFake(t *testing.T, stateName, stateType, fail string) *fakeServer {
	t.Helper()
	var mu sync.Mutex
	moved := map[string]bool{}
	return newFake(t, func(r request) (int, string) {
		mu.Lock()
		defer mu.Unlock()
		has := func(s string) bool { return strings.Contains(r.query, s) }
		id, _ := r.vars.Get("id").(string)
		if id == "ABC-1" {
			id = "i1" // the command is given the key; later reads and writes use the id
		}
		switch {
		case has("teams(first: 1"):
			if strings.EqualFold(r.vars.Get("key").(string), "XYZ") {
				return 200, xyzTeam
			}
			return 200, `{"data":{"teams":{"nodes":[]}}}`
		case has("issueUpdate("):
			if id == "i3" && fail == "write" {
				return 200, `{"data":{"issueUpdate":{"success":false,"issue":null}}}`
			}
			moved[id] = true
			if id == "i1" {
				moved["i2"] = true // Linear takes this one with its parent
			}
			return 200, `{"data":{"issueUpdate":{"success":true,"issue":{"identifier":"` + newKeys[id] +
				`","team":{"key":"XYZ"},"state":{"name":"Todo"}}}}}`
		case has("children(first: 100)"):
			body := moveIssues[id]
			if id == "i1" {
				body = strings.Replace(strings.Replace(body, "%s", stateName, 1), "%s", stateType, 1)
			}
			return 200, `{"data":{"issue":{` + body + `}}}`
		case has("identifier team { key } state { name } labels"):
			if id == "i3" && fail == "reread" {
				return 200, `{"errors":[{"message":"rate limited"}]}`
			}
			switch {
			case id == "i2" && moved[id]:
				return 200, `{"data":{"issue":{"identifier":"XYZ-8","team":{"key":"XYZ"},"state":{"name":"Backlog"},
				 "labels":{"nodes":[{"name":"Refining"}]}}}}`
			case moved[id]:
				return 200, `{"data":{"issue":{"identifier":"` + newKeys[id] + `","team":{"key":"XYZ"},"state":{"name":"Todo"},"labels":{"nodes":[]}}}}`
			}
			return 200, `{"data":{"issue":{"identifier":"x","team":{"key":"ABC"},"state":{"name":"Todo"},"labels":{"nodes":[]}}}}`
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
	f := moveFake(t, "In Review", "started", "")
	got, err := testClient(f, StandInLogin).Move("ABC-1", "xyz")
	if err != nil {
		t.Fatal(err)
	}
	want := `ABC-1 is now XYZ-7
  labels dropped (not in XYZ): Needs Owner
  status 'In Review' is not in XYZ: now 'Doing'
ABC-2 is now XYZ-8
  status 'Todo' set by Linear to 'Backlog'
ABC-3 is now XYZ-9
  labels dropped (not in XYZ): Needs Owner
ABC-4 is now XYZ-10
Left in their own teams: QQQ-5`
	if got.Text != want {
		t.Errorf("text:\n%s\nwant:\n%s", got.Text, want)
	}
	up := f.updates()
	if len(up) != 3 {
		t.Fatalf("%d updates, want ABC-1, ABC-3 and ABC-4: %v", len(up), up)
	}
	// The team label with a namesake moves to it, the workspace label stays, the other is dropped; the started
	// status first in workflow order is taken, not the first listed.
	wants := [][]string{
		{`"id": "i1"`, `"teamId": "t2"`, `"stateId": "x4"`, `"labelIds": [ "xl1", "w1" ]`},
		{`"id": "i3"`, `"stateId": "x2"`, `"labelIds": []`},
		{`"id": "i4"`, `"stateId": "x6"`},
	}
	for i, pieces := range wants {
		for _, piece := range pieces {
			if !strings.Contains(up[i], piece) {
				t.Errorf("update %d %s lacks %s", i, up[i], piece)
			}
		}
	}
	data := oneLine(Encode(got.Data))
	for _, piece := range []string{`"identifier": "XYZ-7"`, `"statusKept": false`, `"droppedLabels": [ "Needs Owner" ]`,
		`"from": "ABC-4"`, `"byLinear": true`, `"leftInOtherTeams": [ "QQQ-5" ]`} {
		if !strings.Contains(data, piece) {
			t.Errorf("--json %s lacks %s", data, piece)
		}
	}
}

func TestMoveKeepsAStatusOfTheSameName(t *testing.T) {
	isolate(t)
	f := moveFake(t, "Todo", "unstarted", "")
	got, err := testClient(f, StandInLogin).Move("ABC-1", "XYZ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(got.Text, "\nABC-2", 2)[0], "status") {
		t.Errorf("text %q tells of a status change for ABC-1", got.Text)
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
			f := moveFake(t, c.state, c.kind, "")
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

func TestMoveFailingAfterItsFirstWriteNamesWhatMoved(t *testing.T) {
	cases := []struct{ fail, err string }{
		{"reread", "Linear error: rate limited; already moved: ABC-1 -> XYZ-7, ABC-2 -> XYZ-8"},
		{"write", "Linear did not move ABC-3; already moved: ABC-1 -> XYZ-7, ABC-2 -> XYZ-8"},
	}
	for _, c := range cases {
		t.Run(c.fail, func(t *testing.T) {
			isolate(t)
			f := moveFake(t, "Todo", "unstarted", c.fail)
			_, err := testClient(f, StandInLogin).Move("ABC-1", "XYZ")
			if err == nil || err.Error() != c.err {
				t.Errorf("error %v, want %q", err, c.err)
			}
		})
	}
}
