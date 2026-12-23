package queue

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// DefaultDaysWithoutOK is the days with no audit that ended ok after which the daemon files an issue, when the table says none.
const DefaultDaysWithoutOK = 3

// MapCaretaker is the name of the one caretaker the daemon has: until projects define their own, any other name is refused.
const MapCaretaker = "map"

// Caretaker is one [[daemon.caretaker]] entry: its name, then the settings of an Audit.
type Caretaker struct {
	Name  string `toml:"name"`
	Audit        // flattened by the reader: the keys sit beside name
}

// Audit is the settings of the map caretaker, as the [[daemon.caretaker]] entry named "map" holds them: the project's map caretaker settings file (relative to the installed release), the
// labels and the priority of the issues the audit files, and the days with no good audit after which it files one. The
// daemon runs the audit's programs by bare name: set-up installs them in the box's program folder.
type Audit struct {
	Settings      string   `toml:"settings"`
	Labels        []string `toml:"labels"`
	Priority      string   `toml:"priority"`
	DaysWithoutOK int      `toml:"days_without_ok"` // optional: DefaultDaysWithoutOK
	// Land turns on the landing of a recorded audit's pull request with no approval. It needs Author, and the audit
	// settings file's protected list.
	Land bool `toml:"land"`
	// Author is the login that opens the audit's pull requests.
	Author string `toml:"author"`
}

// checkCaretakers refuses a [[daemon.caretaker]] list that is not exactly the one entry named "map", or whose entry has its
// settings file or priority left out or unusable: the daemon would otherwise find out when the caretaker's first day comes.
func checkCaretakers(file, folder string, md toml.MetaData, list []Caretaker) error {
	switch {
	case len(list) == 0:
		return nil
	case len(list) > 1:
		return fmt.Errorf("%s: %d [[daemon.caretaker]] entries: the daemon runs one, named %q", file, len(list), MapCaretaker)
	case list[0].Name == "":
		return fmt.Errorf("%s: [[daemon.caretaker]] has no name (the daemon has one, %q)", file, MapCaretaker)
	case list[0].Name != MapCaretaker:
		return fmt.Errorf("%s: [[daemon.caretaker]] name %q is not one the daemon has (%q)", file, list[0].Name, MapCaretaker)
	}
	return checkAudit(file, folder, md, &list[0].Audit)
}

func checkAudit(file, folder string, md toml.MetaData, a *Audit) error {
	for _, key := range []string{"settings", "priority"} {
		if !slices.ContainsFunc(md.Keys(), func(k toml.Key) bool { return slices.Equal(k, toml.Key{"daemon", "caretaker", key}) }) { // IsDefined cannot look inside an array of tables
			return fmt.Errorf("%s: [[daemon.caretaker]] %s is missing", file, key)
		}
	}
	switch {
	case strings.TrimSpace(a.Settings) == "":
		return fmt.Errorf("%s: [[daemon.caretaker]] settings is empty", file)
	case !linear.ValidPriority(a.Priority):
		return fmt.Errorf("%s: [[daemon.caretaker]] priority %q is not one of Linear's (none, urgent, high, medium, low)", file, a.Priority)
	case a.DaysWithoutOK < 0:
		return fmt.Errorf("%s: [[daemon.caretaker]] days_without_ok is %d, a whole number of days from 1 (0 leaves the default)", file, a.DaysWithoutOK)
	}
	if a.Land {
		return checkLand(file, folder, a)
	}
	return nil
}

// checkLand refuses to turn the landing without approval on while it has nothing to hold back with: no author to match, or
// no protected cards in the audit's settings file.
func checkLand(file, folder string, a *Audit) error {
	if strings.TrimSpace(a.Author) == "" {
		return fmt.Errorf("%s: [[daemon.caretaker]] land needs an author", file)
	}
	settings, err := mapcaretaker.LoadSettings(filepath.Join(folder, a.Settings))
	if err != nil {
		return fmt.Errorf("%s: [[daemon.caretaker]] land needs the map caretaker settings: %w", file, err)
	}
	if len(settings.Protected) == 0 {
		return fmt.Errorf("%s: [[daemon.caretaker]] land is on and %s has no protected cards: refused", file, a.Settings)
	}
	return nil
}
