package sources

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
)

// The newest release of a project's tooling, by the tag prefix of each of its release lines ([[daemon.release]] in its factory.toml), read from
// the project's repository on GitHub: the Droplet's "v1.21.0 out" says whether the box runs the newest.
const releaseEvery = 5 * time.Minute

// NewestRelease is the newest tag of one release line; Tag is empty when the repository has none yet. At is when the tag was made, zero when
// GitHub does not say (a tag that is not annotated).
type NewestRelease struct {
	Name, Prefix string
	Tag          string
	At           time.Time
}

// Releases are one project's release lines with their newest tag each.
type Releases struct {
	Project string
	Lines   []NewestRelease
}

// NewerTag is whether tag a is a later release than tag b.
func NewerTag(a, b string) bool { return versionOf(a).compare(versionOf(b)) > 0 }

type version []int

func versionOf(tag string) version {
	var v version
	for _, n := range regexp.MustCompile(`\d+`).FindAllString(tag, -1) {
		x, _ := strconv.Atoi(n)
		v = append(v, x)
	}
	return v
}

// compare is -1, 0 or 1; a missing trailing part is zero.
func (a version) compare(b version) int {
	for i := 0; i < max(len(a), len(b)); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// ReadReleases reads the newest tag of every release line of the project, each its own question: a line with no tag yet has none.
func ReadReleases(g *GitHub) (Releases, error) {
	c, err := g.api()
	if err != nil {
		return Releases{}, err
	}
	out := Releases{Project: g.Repo.Project}
	for _, line := range g.Repo.Releases {
		found, err := newestTag(g, c, line)
		if err != nil {
			return Releases{}, err
		}
		out.Lines = append(out.Lines, found)
	}
	return out, nil
}

// newestTag is the newest tag of the line's pattern, with the time it was made when the tag is annotated.
func newestTag(g *GitHub, c *githubapp.Client, line release.Line) (NewestRelease, error) {
	found := NewestRelease{Name: line.Name, Prefix: line.Prefix}
	type ref struct {
		Ref    string `json:"ref"`
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	// matching-refs ignores per_page and page and gives every match, so it is one conditional read (an unchanged list is a 304, free of the limit).
	body, err := g.get(c, "/repos/"+g.Repo.Repository+"/git/matching-refs/tags/"+url.PathEscape(line.Prefix))
	if err != nil {
		return found, err
	}
	var refs []ref
	if json.Unmarshal(body, &refs) != nil {
		return found, unavailable("GitHub's answer wasn't understood")
	}
	pattern, newest := line.Pattern(), ref{}
	for _, r := range refs {
		tag := strings.TrimPrefix(r.Ref, "refs/tags/")
		if pattern.MatchString(tag) && (found.Tag == "" || NewerTag(tag, found.Tag)) {
			found.Tag, newest = tag, r
		}
	}
	if newest.Object.Type != "tag" { // a lightweight tag has no time of its own
		return found, nil
	}
	body, err = g.get(c, "/repos/"+g.Repo.Repository+"/git/tags/"+url.PathEscape(newest.Object.SHA))
	var annotated struct {
		Tagger struct {
			Date time.Time `json:"date"`
		} `json:"tagger"`
	}
	if err == nil && json.Unmarshal(body, &annotated) == nil {
		found.At = annotated.Tagger.Date.UTC()
	}
	return found, nil
}

// ReleasesSource asks every 5 minutes.
func ReleasesSource(g *GitHub) Source {
	return Named{N: SourceName("release", g.Repo.Project), L: "Newest release", Do: func() (any, error) { return ReadReleases(g) }}
}
