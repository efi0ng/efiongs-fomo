// Package pin is what a pin pull request of efiongs-fomo-agents is made of and how it is judged: the change file and
// the commit message `fomo pin` writes, and the purity check (`fomo pin check`) that accepts a pull request only if it
// holds exactly that text and the published manifest. Writer and judge are one package, so they cannot drift.
package pin

import (
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

const (
	// ManifestPath is the pin, in the package.
	ManifestPath = "skills/efiongs-fomo-map/scripts/tools-manifest.json"
	// CardLine is the line a pin commit may carry: the pin changes what map-launcher.md says.
	CardLine = "Card-checked: docs/map/map-launcher.md"
	// ReleaseBot is the only author of a release the pin may follow, and the only uploader of its manifest.
	ReleaseBot = "factory-agent-release-bot[bot]"
	// SuiteRepo is where the suite's releases are published.
	SuiteRepo = "efi0ng/efiongs-fomo"
)

// ChangeFilePath is the package's change file for a pin of suite.
func ChangeFilePath(suite string) string { return "changes/pin-suite-" + suite + ".md" }

func commitSubject(suite string) string { return "Pin the tools at suite " + suite }

// CommitMessage is the pin commit's message: its subject, and the card line when cardChecked.
func CommitMessage(suite string, cardChecked bool) string {
	if cardChecked {
		return commitSubject(suite) + "\n\n" + CardLine + "\n"
	}
	return commitSubject(suite) + "\n"
}

// ChangeFileText is the pin's change file from the report lines (launcher.PinReport): MAJOR when a tool moves a major
// version, else PATCH, a blank line, then the lines.
func ChangeFileText(report []string) string {
	bump := "PATCH"
	if slices.ContainsFunc(report, func(line string) bool { return strings.HasSuffix(line, "  MAJOR") }) {
		bump = "MAJOR"
	}
	return strings.Join(append([]string{bump, ""}, report...), "\n") + "\n"
}

// ChangeFileFor is ChangeFileText of the move from old to new.
func ChangeFileFor(old, new *manifest.Manifest) string {
	return ChangeFileText(launcher.PinReport(old, new))
}
