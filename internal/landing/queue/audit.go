package queue

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/mapaudit"
)

// DefaultDaysWithoutOK is the days with no audit that ended ok after which the daemon files an issue, when the table says none.
const DefaultDaysWithoutOK = 3

// Audit is the [daemon.audit] table: the project's map audit settings file (relative to the installed release), the
// labels and the priority of the issues the audit files, and the days with no good audit after which it files one. The
// two programs are the tools' names or paths on the daemon's box.
type Audit struct {
	Settings      string   `toml:"settings"`
	Labels        []string `toml:"labels"`
	Priority      string   `toml:"priority"`
	DaysWithoutOK int      `toml:"days_without_ok"` // optional: DefaultDaysWithoutOK
	Program       string   `toml:"program"`         // optional: map-audit
	MapCheck      string   `toml:"map_check"`       // optional: map-check
	// Land turns on the landing of a recorded audit's pull request with no approval. It needs Author, and the audit
	// settings file's protected list.
	Land bool `toml:"land"`
	// Author is the login that opens the audit's pull requests.
	Author string `toml:"author"`
}

// checkAudit refuses a [daemon.audit] table with its settings file or priority left out or unusable: the daemon would
// otherwise find out when the audit's first day comes.
func checkAudit(file, folder string, md toml.MetaData, a *Audit) error {
	if a == nil {
		return nil
	}
	for _, key := range []string{"settings", "priority"} {
		if !md.IsDefined("daemon", "audit", key) {
			return fmt.Errorf("%s: [daemon.audit] %s is missing", file, key)
		}
	}
	switch {
	case strings.TrimSpace(a.Settings) == "":
		return fmt.Errorf("%s: [daemon.audit] settings is empty", file)
	case !linear.ValidPriority(a.Priority):
		return fmt.Errorf("%s: [daemon.audit] priority %q is not one of Linear's (none, urgent, high, medium, low)", file, a.Priority)
	case a.DaysWithoutOK < 0:
		return fmt.Errorf("%s: [daemon.audit] days_without_ok is %d, a whole number of days from 1 (0 leaves the default)", file, a.DaysWithoutOK)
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
		return fmt.Errorf("%s: [daemon.audit] land needs an author", file)
	}
	settings, err := mapaudit.LoadSettings(filepath.Join(folder, a.Settings))
	if err != nil {
		return fmt.Errorf("%s: [daemon.audit] land needs the map audit settings: %w", file, err)
	}
	if len(settings.Protected) == 0 {
		return fmt.Errorf("%s: [daemon.audit] land is on and %s has no protected cards: refused", file, a.Settings)
	}
	return nil
}
