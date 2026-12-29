package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// Claim: the Factory's own review.toml loads and runs its reviews in OpenCode.
func TestTheFactorysReviewSettingsLoadAndNameOpenCode(t *testing.T) {
	c, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	if c.Harness != "opencode" {
		t.Errorf("harness %q", c.Harness)
	}
}

// Claim 1: install and check name the OpenCode version of the pins file, and check compares with that version, not with npm's latest.
func TestTheFactorysReviewSettingsInstallTheVersionThePinsFileHolds(t *testing.T) {
	c, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := pins.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name != "opencode" {
			continue
		}
		if want := tool.Npm + "@" + tool.Version; !slices.Contains(strings.Fields(c.Commands.Install), want) || !strings.Contains(c.Commands.Install, `npm install -g --prefix "$REVIEW_ROOT/opencode" `+want) {
			t.Errorf("install does not hold the exact package %q", want)
		}
		if want := "want=" + tool.Version + ";"; !strings.Contains(c.Commands.Check, want) || strings.Contains(c.Commands.Check, "npm view") {
			t.Errorf("check does not compare with %q", want)
		}
		return
	}
	t.Fatal("the pins file has no opencode")
}

// Claim 1: setup fetches, and takes from the image, the Go of the pins file, and install the same Node, so a raised pin that
// review.toml does not follow is red here and not a review on the old version.
func TestTheFactorysReviewSettingsNameTheGoAndNodeOfThePinsFile(t *testing.T) {
	c, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := pins.Image()
	if err != nil {
		t.Fatal(err)
	}
	version := map[string]pins.Tool{}
	for _, tool := range tools {
		version[tool.Name] = tool
	}
	gotool := version["go"]
	d, _ := gotool.Download(pins.LinuxAMD64)
	for _, want := range []string{"GO_VERSION=" + gotool.Version + " ", "GO_SHA256=" + d.SHA256 + " "} {
		if !strings.Contains(c.Commands.Setup, want) {
			t.Errorf("setup does not hold %q", want)
		}
	}
	node := version["node"].Version
	for _, want := range []string{"NODE24_VERSION=" + node + " ", "/dist/v" + node + "/node-v" + node + "-linux-x64.tar.xz "} {
		if !strings.Contains(c.Commands.Install, want) {
			t.Errorf("install does not hold %q", want)
		}
	}
}

// Claim: the caretaker's session installs what the review does, so the pins tests above hold for it too. Its two differences:
// only bin/opencode is removed, so setup's shims stay, and check says where the tools came from.
func TestTheFactorysCaretakerSessionInstallsAsTheReviewDoes(t *testing.T) {
	review, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	caretaker, err := config.LoadSession("../../../caretaker-review.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(review.Commands.Install, "\"$REVIEW_ROOT/bin\" &&\n", "\"$REVIEW_ROOT/bin/opencode\" &&\n", 1)
	if want == review.Commands.Install || caretaker.Commands.Install != want {
		t.Error("install is not review.toml's with only bin/opencode removed")
	}
	if caretaker.Commands.Check != review.Commands.Check+` && cat "$REVIEW_ROOT/sources"` {
		t.Error("check is not review.toml's")
	}
}
