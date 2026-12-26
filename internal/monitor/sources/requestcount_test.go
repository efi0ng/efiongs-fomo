package sources

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

// Claim: each reading of one project costs a known number of GitHub requests, and the same reading again with nothing changed costs the
// rate limit nothing (every request answered 304), so a window left open can't use up the App's hourly limit. GitHub's matching-refs list
// ignores per_page and page and gives all its refs (150 here, more than a page): a reader that pages it asks forever.
func TestEachReadingMakesAKnownNumberOfRequestsAndAnUnchangedSecondReadIsAllNotModified(t *testing.T) {
	const api = "/repos/acme/app"
	refs := make([]string, 150)
	for i := range refs {
		kind := "commit"
		if i == len(refs)-1 {
			kind = "tag"
		}
		refs[i] = fmt.Sprintf(`{"ref": "refs/tags/tools-v1.%d.0", "object": {"sha": "sha%d", "type": %q}}`, i, i, kind)
	}
	pulls := func(n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			number := 43 + i
			out = append(out, pull(number, fmt.Sprintf("wip/plan-%d-x", number), "", "2026-12-04T09:00:00Z"))
		}
		return out
	}
	bodies := func(open int) map[string]string {
		m := map[string]string{
			api + "/pulls?state=open&per_page=100&page=1":                           "[" + strings.Join(pulls(open), ",") + "]",
			api + "/pulls?state=all&sort=updated&direction=desc&per_page=100":       "[" + strings.Join([]string{pull(43, "wip/plan-1-a", "2026-12-04T08:00:00Z", "2026-12-04T08:00:00Z"), pull(42, "wip/plan-2-b", "2026-12-03T10:00:00Z", "2026-12-03T10:00:00Z")}, ",") + "]",
			api + "/issues/comments?since=2026-12-02T00:00:00Z&per_page=100&page=1": "[]",
			api + "/git/tags/sha149":                                                `{"tagger": {"date": "2026-12-03T10:00:00Z"}}`,
			api + "/issues/comments?since=2026-12-04T00:00:00Z&per_page=100&page=1": "[]",
		}
		for i := 0; i < open; i++ {
			n := 43 + i
			m[fmt.Sprintf("%s/pulls/%d/reviews?per_page=100&page=1", api, n)] = "[]"
			m[fmt.Sprintf("%s/issues/%d/events?per_page=100&page=1", api, n)] = "[]"
			m[fmt.Sprintf("%s/pulls/%d", api, n)] = fmt.Sprintf(`{"number": %d, "mergeable": true}`, n)
			m[api+"/commits/abc/statuses?per_page=100&page=1"] = "[]"
		}
		return m
	}
	for _, tc := range []struct {
		name       string
		open       int
		read       func(*GitHub) error
		cold, warm int // requests of a first read (the two for the App's token included) and of the same read again
	}{
		{"one open pull request", 1, func(g *GitHub) error { _, err := ReadPullRequests(g); return err }, 7, 5},
		{"two open pull requests", 2, func(g *GitHub) error { _, err := ReadPullRequests(g); return err }, 11, 9},
		{"merged pull requests", 1, func(g *GitHub) error { _, err := ReadMergedPullRequests(g, now); return err }, 4, 2},
		{"today's spend", 1, func(g *GitHub) error {
			r := ReadSafely(SpendSource(g, func() time.Time { return now }, func(time.Time) ([]results.Record, bool) { return nil, true }, Limits{}))
			if _, ok := Value[SpendToday](r); !ok {
				return fmt.Errorf("%+v", r)
			}
			return nil
		}, 3, 1},
		{"the newest release", 1, func(g *GitHub) error {
			r, err := ReadReleases(g)
			if err == nil && (len(r.Lines) != 1 || r.Lines[0].Tag != "tools-v1.149.0") {
				err = fmt.Errorf("%+v", r)
			}
			return err
		}, 4, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := repoOf("app")
			repo.Releases = []release.Line{{Name: "tools", Prefix: "tools-v"}}
			gh := &fakeGitHub{bodies: bodies(tc.open), refs: "[" + strings.Join(refs, ",") + "]", cap: 40}
			g, h := githubFor(t, repo, nil)
			h.answer = gh.reply
			if err := tc.read(g); err != nil {
				t.Fatalf("the first read: %v (%d requests)", err, len(gh.log))
			}
			cold := len(h.urls())
			if cold != tc.cold {
				t.Errorf("a first read makes %d requests, want %d: %v", cold, tc.cold, h.urls())
			}
			mark := len(gh.log)
			if err := tc.read(g); err != nil {
				t.Fatalf("the second read: %v", err)
			}
			again := gh.since(mark)
			if len(again) != tc.warm || len(h.urls())-cold != tc.warm {
				t.Errorf("an unchanged read makes %d requests, want %d: %v", len(h.urls())-cold, tc.warm, again)
			}
			for _, a := range again {
				if a.status != 304 {
					t.Errorf("%s answered %d, not 304: it counts against the limit", a.target, a.status)
				}
			}
		})
	}
}

// Claim: a list that never ends (an endpoint that ignores page) is "can't tell" after a fixed number of pages, never an endless read.
func TestAListThatNeverEndsIsReadAsCantTellAfterAFixedNumberOfPages(t *testing.T) {
	full := "[" + strings.Repeat(`{"ref": "refs/tags/x"},`, githubPage-1) + `{"ref": "refs/tags/x"}]`
	gh := &fakeGitHub{refs: full, cap: 2 * maxPages}
	g, h := githubFor(t, repoOf("app"), nil)
	h.answer = gh.reply
	c, err := g.api()
	if err != nil {
		t.Fatal(err)
	}
	_, err = getAll[map[string]string](g, c, "/repos/acme/app/git/matching-refs/tags/x")
	var cant *Unavailable
	if !errors.As(err, &cant) || len(gh.log) != maxPages {
		t.Errorf("%v after %d requests", err, len(gh.log))
	}
}
