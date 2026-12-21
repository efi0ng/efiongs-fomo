package sources

import (
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
)

// Claim: the Droplet's "vX out" is the newest tag of the project's own release line (its [[daemon.release]] prefix), taken by version and not by
// name, with another line's tags, a pre-release and a tag that is no release left out.
func TestTheNewestReleaseIsTheHighestVersionTagOfTheProjectsOwnPrefixAndRepositoryOnly(t *testing.T) {
	const api = apiRoot + "/repos/acme/app"
	repo := repoOf("app")
	repo.Releases = []release.Line{{Name: "tools", Prefix: "tools-v"}, {Name: "app", Prefix: "app-v"}}
	tag := func(name, kind string) string {
		return `{"ref": "refs/tags/` + name + `", "object": {"sha": "sha-` + name + `", "type": "` + kind + `"}}`
	}
	g, _ := githubFor(t, repo, map[string]recorded{
		"GET " + api + "/git/matching-refs/tags/tools-v?per_page=100&page=1": okReply("[" + tag("tools-v1.9.0", "tag") + "," + tag("tools-v1.21.0", "tag") + "," + tag("tools-v1.21.0-rc1", "tag") + "," + tag("tools-v1.3.12", "commit") + "]"),
		"GET " + api + "/git/tags/sha-tools-v1.21.0":                         okReply(`{"tagger": {"date": "2026-12-03T10:00:00Z"}}`),
		"GET " + api + "/git/matching-refs/tags/app-v?per_page=100&page=1":   okReply("[]"),
	})
	got, err := ReadReleases(g)
	if err != nil || got.Project != "app" || len(got.Lines) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if l := got.Lines[0]; l.Name != "tools" || l.Tag != "tools-v1.21.0" || !l.At.Equal(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("the newest by version, with the time of its tag: %+v", l)
	}
	if l := got.Lines[1]; l.Name != "app" || l.Tag != "" {
		t.Errorf("a line with no tag yet has none: %+v", l)
	}
	if !NewerTag("tools-v1.21.0", "tools-v1.9.0") || NewerTag("tools-v1.9.0", "tools-v1.21.0") {
		t.Error("versions are compared as numbers, not as text")
	}
}
