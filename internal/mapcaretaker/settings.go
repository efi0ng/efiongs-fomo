// Package mapcaretaker judges a project's map caretaker with no model: the report grammar, the acceptance rules a card's edit
// must meet, the guard on what the pass left in the clone, and the settling of a card that fails. The pass and the
// submit use it, so they cannot disagree. Nothing here names a project: every project fact is in Settings.
package mapcaretaker

import (
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// ProjectCheck is one of the project's own checks, run on the pod after the pass.
type ProjectCheck struct {
	Name    string `toml:"name"`
	Command string `toml:"command"`
}

// Settings is a project's map caretaker settings file.
type Settings struct {
	// Protected are the file names of the cards the audit never offers and never changes.
	Protected []string `toml:"protected"`
	// BranchPrefix starts the name of an audit's branch.
	BranchPrefix string `toml:"branch_prefix"`
	// CardDir is the folder of cards, relative to the repository root.
	CardDir string `toml:"card_dir"`
	// PrinciplesCard is the file name of the principles card; it is never changed either.
	PrinciplesCard string `toml:"principles_card"`
	// MapPrompt and InvariantPrompt are the files of the two passes' prompts, relative to the repository root.
	MapPrompt       string `toml:"map_prompt"`
	InvariantPrompt string `toml:"invariant_prompt"`
	// Checks are the project's own check commands. WordLimitCommand counts a card's words against its limit.
	Checks           []ProjectCheck `toml:"checks"`
	WordLimitCommand string         `toml:"word_limit_command"`
}

// LoadSettings reads and checks the settings file at file.
func LoadSettings(file string) (Settings, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, fmt.Errorf("map caretaker settings: %w", err)
	}
	var s Settings
	if err := tomlstrict.Decode(string(data), file, &s); err != nil {
		return Settings{}, err
	}
	if s.CardDir = path.Clean(s.CardDir); !isRelative(s.CardDir) {
		return Settings{}, fmt.Errorf("%s: card_dir must be a folder inside the repository", file)
	}
	for _, name := range append([]string{s.PrinciplesCard}, s.Protected...) {
		if name == "" || strings.ContainsAny(name, `/\`) || !strings.HasSuffix(name, ".md") {
			return Settings{}, fmt.Errorf("%s: %q is not a card file name", file, name)
		}
	}
	return s, nil
}

func isRelative(p string) bool {
	return p != "." && p != ".." && !path.IsAbs(p) && !strings.HasPrefix(p, "../")
}

// IsProtected is true for a card file name the audit must not offer or change: the protected list and the principles card.
func (s Settings) IsProtected(name string) bool {
	if name == s.PrinciplesCard {
		return true
	}
	for _, p := range s.Protected {
		if p == name {
			return true
		}
	}
	return false
}

// CardPath is the repository path of a card file name.
func (s Settings) CardPath(name string) string { return s.CardDir + "/" + name }

// IndexPath is the repository path of the card index.
func (s Settings) IndexPath() string { return s.CardDir + "/README.md" }
