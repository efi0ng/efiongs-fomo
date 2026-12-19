package queue

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// Check is one [[daemon.check]] table: a project's own scheduled check. Its command prints what it found as one JSON
// object (see the schedule/check package), run in the installed release; the daemon files one issue for each new set
// of findings, with these labels and this priority.
type Check struct {
	Name     string   `toml:"name"`     // lower-case letters, digits and -, starting with a letter: it names the check's folder and state
	Command  []string `toml:"command"`  // the program and its arguments, never a shell line
	Labels   []string `toml:"labels"`   // may be none: a project with no label files by its team alone
	Priority string   `toml:"priority"` // one of Linear's: none, urgent, high, medium, low
}

var checkName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// checkChecks refuses a check with its name, command or priority missing or unusable, or a name used twice: the daemon
// would otherwise find out when the check's day comes.
func checkChecks(file string, checks []Check) error {
	seen := map[string]bool{}
	for i, c := range checks {
		switch {
		case !checkName.MatchString(c.Name):
			return fmt.Errorf("%s: [[daemon.check]] %d: name %q is lower-case letters, digits and -, starting with a letter", file, i+1, c.Name)
		case len(c.Command) == 0 || strings.TrimSpace(c.Command[0]) == "":
			return fmt.Errorf("%s: [[daemon.check]] %d (%s): command is missing or empty", file, i+1, c.Name)
		case !linear.ValidPriority(c.Priority):
			return fmt.Errorf("%s: [[daemon.check]] %d (%s): priority %q is not one of Linear's (none, urgent, high, medium, low)", file, i+1, c.Name, c.Priority)
		case seen[c.Name]:
			return fmt.Errorf("%s: [[daemon.check]] %s is listed twice", file, c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// LinearTeam is the file's top-level linear_team: where a check's issues are filed. It reads no other table.
func LinearTeam(folder string) (string, error) {
	file := filepath.Join(folder, "factory.toml")
	var doc struct {
		Team string `toml:"linear_team"`
	}
	if _, err := toml.DecodeFile(file, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	if strings.TrimSpace(doc.Team) == "" {
		return "", fmt.Errorf("%s: linear_team is missing", file)
	}
	return doc.Team, nil
}
