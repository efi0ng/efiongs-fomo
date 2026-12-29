package job

import "testing"

// Claim: the Factory's own factory.toml, caretaker settings and session settings are what the job accepts, and neither
// protected card can be taken.
func TestTheFactorysOwnCaretakerSettingsAreAcceptedByTheJob(t *testing.T) {
	const root = "../../.."
	r := &runner{o: Options{Project: root, Card: "map-caretaker.md", Session: "caretaker-review.toml"}}
	if why := r.fromProject(); why != "" {
		t.Fatal(why)
	}
	settings, _, why := r.load(root)
	if why != "" {
		t.Fatal(why)
	}
	for _, card := range []string{"principles.md", "quality-profile.md"} {
		if !settings.IsProtected(card) {
			t.Errorf("%s is open to the caretaker", card)
		}
	}
}
