package linear

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// advisoryFake is a Linear whose open issues are the given JSON nodes; it answers a comment or a create with success.
func advisoryFake(t *testing.T, issues string) *fakeServer {
	return newFake(t, func(r request) (int, string) {
		switch {
		case strings.Contains(r.query, "issues(filter"):
			return 200, `{"data":{"issues":{"nodes":[` + issues + `],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}`
		case strings.Contains(r.query, "teams("):
			return 200, `{"data":{"teams":{"nodes":[{"id":"t1","key":"ABC","name":"A","states":{"nodes":[{"id":"s1","name":"Backlog","type":"backlog"}]},"labels":{"nodes":[{"id":"l1","name":"deps"}]}}]}}}`
		case strings.Contains(r.query, "commentCreate"):
			return 200, `{"data":{"commentCreate":{"success":true,"comment":{"id":"c1"}}}}`
		case strings.Contains(r.query, "issueCreate"):
			return 200, `{"data":{"issueCreate":{"success":true,"issue":{"identifier":"ABC-9","title":"x","url":"u"}}}}`
		}
		return 500, `{"errors":[{"message":"unexpected"}]}`
	})
}

func fileAdvisories(t *testing.T, issues, advisories string) (*Result, []request) {
	t.Helper()
	isolate(t)
	f := advisoryFake(t, issues)
	file := filepath.Join(t.TempDir(), "advisories.json")
	if err := os.WriteFile(file, []byte(advisories), 0o600); err != nil {
		t.Fatal(err)
	}
	o := AdvisoryOptions{Team: "ABC", Label: "deps", Languages: DefaultLanguages, Now: func() time.Time { return time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC) }}
	r, err := testClient(f, StandInLogin).FileAdvisories(file, o, OSEnv())
	if err != nil {
		t.Fatal(err)
	}
	var writes []request
	for _, q := range f.requests() {
		if strings.Contains(q.query, "mutation") {
			writes = append(writes, q)
		}
	}
	return r, writes
}

const oneAdvisory = `[{"id":"GO-2026-0001","package":"example.test/m","tool":"govulncheck","detail":"fixed in v1.2.3"}]`

// Claim: an open issue of the title from another day gets the new advisories as a comment.
func TestAnAdvisoryGoesAsACommentToTheOpenIssueOfAnotherDay(t *testing.T) {
	r, writes := fileAdvisories(t, `{"identifier":"ABC-4","title":"Deal with Go dependency advisories 2026-11-30","description":"GO-2026-0099","comments":{"nodes":[]}}`, oneAdvisory)
	if len(writes) != 1 || !strings.Contains(writes[0].query, "commentCreate") || !strings.Contains(string(writes[0].body), "GO-2026-0001") {
		t.Fatalf("writes %v", writes)
	}
	if r.Text != "added GO-2026-0001 to ABC-4" {
		t.Errorf("report %q", r.Text)
	}
	// a title that only starts with the expected one is another issue
	_, writes = fileAdvisories(t, `{"identifier":"ABC-5","title":"Deal with Go dependency advisories for the tools","description":null,"comments":{"nodes":[]}}`, oneAdvisory)
	if len(writes) != 1 || !strings.Contains(writes[0].query, "issueCreate") {
		t.Errorf("an unrelated title took the comment: %v", writes)
	}
}

// Claim: with no open issue of the title, one is created in Backlog with today's date and the label.
func TestAnAdvisoryWithNoOpenIssueCreatesOneInBacklogWithTodaysDate(t *testing.T) {
	r, writes := fileAdvisories(t, `{"identifier":"ABC-4","title":"Deal with Python dependency advisories 2026-11-30","description":null,"comments":{"nodes":[]}}`, oneAdvisory)
	if len(writes) != 1 || !strings.Contains(writes[0].query, "issueCreate") {
		t.Fatalf("writes %v", writes)
	}
	in := asObject(writes[0].vars.Get("input"))
	if in.Get("title") != "Deal with Go dependency advisories 2026-12-22" || in.Get("stateId") != "s1" || len(asList(in.Get("labelIds"))) != 1 {
		t.Errorf("input %v", in)
	}
	if !strings.Contains(r.Text, "created 'Deal with Go dependency advisories 2026-12-22' in Backlog: GO-2026-0001") {
		t.Errorf("report %q", r.Text)
	}
}

// Claim: an advisory an open issue names only in a comment is skipped, and nothing is written for it; a longer id is not it.
func TestAnAdvisoryAnOpenIssueNamesInACommentIsSkipped(t *testing.T) {
	issue := `{"identifier":"ABC-4","title":"Other","description":null,"comments":{"nodes":[{"body":"seen GO-2026-0001, fix pending"},{"body":"GO-2026-00019 is another"}]}}`
	r, writes := fileAdvisories(t, issue, `[{"id":"GO-2026-0001","package":"p","tool":"govulncheck","detail":"d"}]`)
	if len(writes) != 0 || r.Text != "GO-2026-0001 (p) already has an open issue" {
		t.Errorf("writes %d, report %q", len(writes), r.Text)
	}
	_, writes = fileAdvisories(t, `{"identifier":"ABC-4","title":"Other","description":"XGO-2026-0001 and GO-2026-0001-2","comments":{"nodes":[]}}`, oneAdvisory)
	if len(writes) != 1 {
		t.Errorf("an id inside a longer one counted as named: %d writes", len(writes))
	}
	_, writes = fileAdvisories(t, issue, `[{"id":"GO-2026-0001","package":"p","tool":"govulncheck"},{"id":"GO-2026-0002","package":"p","tool":"govulncheck"}]`)
	if len(writes) != 1 || strings.Contains(string(writes[0].body), "GO-2026-0001") {
		t.Errorf("only the new one is filed: %d writes", len(writes))
	}
}
