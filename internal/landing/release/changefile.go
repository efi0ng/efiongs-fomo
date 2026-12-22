package release

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Steps are the first lines a change file may have.
var Steps = []string{"MAJOR", "MINOR", "PATCH"}

// readmeName is the file beside a line's change files that says what one holds; it is not one.
const readmeName = "README.md"

// LoadLines reads the [[daemon.release]] lines of a factory.toml and no other table, so a project that runs only the checks of
// a branch need not describe the landing daemon.
func LoadLines(file string) ([]Line, error) {
	var doc struct {
		Daemon struct {
			Release []Line `toml:"release"`
		} `toml:"daemon"`
	}
	if _, err := toml.DecodeFile(file, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := ValidateLines(doc.Daemon.Release); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return doc.Daemon.Release, nil
}

// IsChangeFile is whether p (a repository path) is a change file of one of the lines: a .md straight in its folder, but the README.
func IsChangeFile(lines []Line, p string) bool {
	dir, name := path.Split(strings.ReplaceAll(p, `\`, "/"))
	return strings.HasSuffix(name, ".md") && name != readmeName &&
		slices.ContainsFunc(lines, func(l Line) bool { return dir == l.Changes+"/" })
}

// CheckChangeFile refuses a change file whose first line is not a step or that has no notes below it, in words that start with its path.
func CheckChangeFile(p, text string) error {
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")), "\n")
	step := strings.TrimSpace(lines[0])
	if !slices.Contains(Steps, step) {
		return fmt.Errorf("%s: the first line must be one of MAJOR, MINOR, PATCH, not '%s'", p, step)
	}
	if strings.TrimSpace(strings.Join(lines[1:], "\n")) == "" {
		return fmt.Errorf("%s: no notes below the %s line", p, step)
	}
	return nil
}

// ReadChangeFile is CheckChangeFile on the file at disk.
func ReadChangeFile(disk, name string) error {
	text, err := os.ReadFile(disk)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return CheckChangeFile(name, string(text))
}
