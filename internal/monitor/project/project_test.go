package project

import (
	"os"
	"path/filepath"
	"testing"
)

const planTOML = "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n"

const reviewTOML = `model = "m"
[git]
repo_url = "https://example.invalid/x.git"
[github]
marker = "acme-review"
logins = ["acme-eva[bot]", "acme-one[bot]"]
[store]
endpoint_env = "X"
`

func checkout(t *testing.T, factory, review string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"factory.toml": factory, "review.toml": review} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A project with no landing says its review marker and bots in review.toml's [github]; factory.toml's own bots win.
func TestReadTakesMarkerAndBotsFromReviewSettingsWithoutLanding(t *testing.T) {
	f, err := Read(checkout(t, planTOML, reviewTOML), false)
	if err != nil {
		t.Fatal(err)
	}
	if f.ReviewMarker != "acme-review" || f.DevBot != "acme-eva[bot]" || f.LandingBot != "acme-one[bot]" {
		t.Errorf("marker %q, bots %q and %q", f.ReviewMarker, f.DevBot, f.LandingBot)
	}
	f, err = Read(checkout(t, "dev_bot = \"mine[bot]\"\n"+planTOML, reviewTOML), false)
	if err != nil {
		t.Fatal(err)
	}
	if f.DevBot != "mine[bot]" || f.LandingBot != "acme-one[bot]" {
		t.Errorf("bots %q and %q", f.DevBot, f.LandingBot)
	}
}

// No review.toml, or one without [github]: nothing is read, as before.
func TestReadLeavesMarkerEmptyWithoutReviewSettings(t *testing.T) {
	for _, review := range []string{"", "model = \"m\"\n"} {
		f, err := Read(checkout(t, planTOML, review), false)
		if err != nil {
			t.Fatal(err)
		}
		if f.ReviewMarker != "" || f.DevBot != "" || f.LandingBot != "" {
			t.Errorf("review.toml %q gave %q, %q, %q", review, f.ReviewMarker, f.DevBot, f.LandingBot)
		}
	}
}
