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
		if want := tool.Npm + "@" + tool.Version; !slices.Contains(strings.Fields(c.Commands.Install), want) || !strings.Contains(c.Commands.Install, "npm install -g "+want) {
			t.Errorf("install does not hold the exact package %q", want)
		}
		if want := "want=" + tool.Version + ";"; !strings.Contains(c.Commands.Check, want) || strings.Contains(c.Commands.Check, "npm view") {
			t.Errorf("check does not compare with %q", want)
		}
		return
	}
	t.Fatal("the pins file has no opencode")
}
