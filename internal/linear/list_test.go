package linear

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// listFake serves issues in pages of one, and records each request's filter and cursor.
func listFake(t *testing.T) *fakeServer {
	issues := []string{
		`{"identifier":"ABC-3","title":"Third é","state":{"name":"Todo","type":"unstarted"},"labels":{"nodes":[{"name":"x"}]},
		  "projectMilestone":{"name":"M1"},"description":"d3","url":"u3","createdAt":"2026-03-01","comments":{"nodes":[{"body":"c3"}]}}`,
		`{"identifier":"ABC-2","title":"Second","state":{"name":"Done","type":"completed"},"labels":{"nodes":[]},"projectMilestone":null,
		  "description":null,"url":"u2","createdAt":"2026-02-01","comments":{"nodes":[]}}`,
	}
	return newFake(t, func(r request) (int, string) {
		page := 0
		if after, _ := r.vars.Get("after").(string); after != "" {
			fmt.Sscanf(after, "cursor-%d", &page)
		}
		more := page+1 < len(issues)
		return 200, fmt.Sprintf(`{"data":{"issues":{"nodes":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":"cursor-%d"}}}}`,
			issues[page], more, page+1)
	})
}

func TestListOptions(t *testing.T) {
	cases := []struct {
		name       string
		opts       ListOptions
		wantFilter string
		wantFirst  string
		wantPages  int
	}{
		{"unchanged: one page of at most 100", ListOptions{Team: "ABC"},
			`{"team":{"key":{"eq":"ABC"}}}`, "first: 100,", 1},
		{"one label is today's any-case filter", ListOptions{Team: "ABC", Labels: []string{"Catalog"}},
			`{"team":{"key":{"eq":"ABC"}},"labels":{"name":{"eqIgnoreCase":"Catalog"}}}`, "first: 100,", 1},
		{"several labels must all match", ListOptions{Team: "ABC", Labels: []string{"a", "b"}},
			`{"team":{"key":{"eq":"ABC"}},"and":[{"labels":{"name":{"eqIgnoreCase":"a"}}},{"labels":{"name":{"eqIgnoreCase":"b"}}}]}`, "first: 100,", 1},
		{"open only leaves out completed, canceled and duplicate, with a status name besides", ListOptions{Team: "ABC", OpenOnly: true, Status: "Todo"},
			`{"team":{"key":{"eq":"ABC"}},"state":{"name":{"eqIgnoreCase":"Todo"},"type":{"nin":["completed","canceled","duplicate"]}}}`, "first: 100,", 1},
		{"every page follows endCursor", ListOptions{Team: "ABC", AllPages: true},
			`{"team":{"key":{"eq":"ABC"}}}`, "first: 100,", 2},
		{"full fields use pages of 50", ListOptions{Team: "ABC", Full: true, AllPages: true},
			`{"team":{"key":{"eq":"ABC"}}}`, "first: 50,", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			f := listFake(t)
			got, err := testClient(f, StandInLogin).List(c.opts, OSEnv())
			if err != nil {
				t.Fatal(err)
			}
			seen := f.requests()
			if len(seen) != c.wantPages || len(got) != c.wantPages {
				t.Fatalf("%d requests, %d issues, want %d", len(seen), len(got), c.wantPages)
			}
			// The decoded filter keeps Go's map order; compare as parsed JSON.
			var want, have any
			json.Unmarshal([]byte(c.wantFilter), &want)
			json.Unmarshal([]byte(Encode(seen[0].vars.Get("filter"))), &have)
			if fmt.Sprint(want) != fmt.Sprint(have) {
				t.Errorf("filter %s, want %s", Encode(seen[0].vars.Get("filter")), c.wantFilter)
			}
			if !strings.Contains(seen[0].query, c.wantFirst) {
				t.Errorf("query %s", seen[0].query)
			}
			if c.wantPages == 2 && seen[1].vars.Get("after") != "cursor-1" {
				t.Errorf("second page asked after %v", seen[1].vars.Get("after"))
			}
		})
	}
}

func TestListFullKeepsTheNestedShapeCallersRead(t *testing.T) {
	isolate(t)
	got, err := testClient(listFake(t), StandInLogin).List(ListOptions{Team: "ABC", Full: true}, OSEnv())
	if err != nil {
		t.Fatal(err)
	}
	first := asObject(got[0])
	if typ := asObject(first.Get("state")).Get("type"); typ != "unstarted" {
		t.Errorf("state.type %v", typ)
	}
	if body := asObject(nodes(first.Get("comments"))[0]).Get("body"); body != "c3" {
		t.Errorf("comments.nodes[0].body %v", body)
	}
	for key, want := range map[string]any{"description": "d3", "url": "u3", "createdAt": "2026-03-01", "identifier": "ABC-3"} {
		if first.Get(key) != want {
			t.Errorf("%s = %v, want %v", key, first.Get(key), want)
		}
	}
	// The same list still reads as a plain list.
	if text := FormatList(got); text != "ABC-3  [Todo]  Third é  (x)  [milestone: M1]" {
		t.Errorf("text %q", text)
	}
	if FormatList(nil) != "(no issues)" {
		t.Error("an empty list reads (no issues)")
	}
}
