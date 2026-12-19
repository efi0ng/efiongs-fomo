package release

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What a release is made of, as pure functions: change files in, the release's text and file changes out. A plan that
// changes a line's code adds <changes>/<plan>.md: a first line MAJOR, MINOR or PATCH, then the notes. A release takes
// every change file waiting, picks the next version (the line's newest tag plus the largest step), adds a section to
// the line's changelog and says which files to delete, so the folder holds only what is not yet released.

var steps = []string{"PATCH", "MINOR", "MAJOR"} // smallest first

const readme = "README.md"

// ChangeFileError is a change file that cannot be read; its words start with its path and end with a full stop.
type ChangeFileError struct{ Path, Reason string }

func (e ChangeFileError) Error() string { return e.Path + ": " + e.Reason + "." }

// ChangeFile is one parsed change file.
type ChangeFile struct{ Path, Plan, Step, Notes string }

// Made is a release before git has it.
type Made struct {
	Tag        string
	Previous   string // the rollback target; "" for a line's first release
	Plans      []string
	Changelog  string // the whole changelog with the new section in
	TagMessage string
	Delete     []string // the change files this release used
}

// ParseChangeFile reads the step on the first non-blank line and the notes below it; an error names path.
func ParseChangeFile(p, text string) (ChangeFile, error) {
	text = strings.TrimSpace(strings.TrimLeft(text, string(rune(0xFEFF))))
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\n")
	step := strings.TrimSpace(lines[0])
	if !slices.Contains(steps, step) {
		return ChangeFile{}, ChangeFileError{p, fmt.Sprintf("the first line must be one of MAJOR, MINOR, PATCH, not '%s'", step)}
	}
	notes := strings.TrimSpace(strings.Join(lines[1:], "\n"))
	if notes == "" {
		return ChangeFile{}, ChangeFileError{p, "no notes below the " + step + " line"}
	}
	base := path.Base(p)
	return ChangeFile{Path: p, Plan: strings.TrimSuffix(base, path.Ext(base)), Step: step, Notes: notes}, nil
}

// IsChangeFile says p is a change file of the line: a .md file straight in its folder, but the README.
func (l Line) IsChangeFile(p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	name := path.Base(p)
	return path.Dir(p) == l.Changes && strings.HasSuffix(name, ".md") && name != readme
}

// version is the three numbers of a tag of the line.
func (l Line) version(tag string) [3]int {
	var v [3]int
	for i, n := range strings.Split(strings.TrimPrefix(tag, l.Prefix), ".") {
		if i < 3 {
			v[i], _ = strconv.Atoi(n)
		}
	}
	return v
}

// NewestTag is the line's newest tag among tags, by number, "" when it has none.
func (l Line) NewestTag(tags []string) string {
	newest, pattern := "", l.Pattern()
	for _, t := range tags {
		if pattern.MatchString(t) && (newest == "" || l.newer(t, newest)) {
			newest = t
		}
	}
	return newest
}

func bump(v [3]int, step string) [3]int {
	switch step {
	case "MAJOR":
		return [3]int{v[0] + 1, 0, 0}
	case "MINOR":
		return [3]int{v[0], v[1] + 1, 0}
	}
	return [3]int{v[0], v[1], v[2] + 1}
}

// NextTag is the tag after the line's newest in tags for the largest of the steps; a line's first release is 1.0.0.
func (l Line) NextTag(tags []string, got []string) (tag, previous string) {
	previous = l.NewestTag(tags)
	v := [3]int{1, 0, 0}
	if previous != "" {
		largest := 0
		for _, s := range got {
			largest = max(largest, slices.Index(steps, s))
		}
		v = bump(l.version(previous), steps[largest])
	}
	return fmt.Sprintf("%s%d.%d.%d", l.Prefix, v[0], v[1], v[2]), previous
}

func section(tag, date string, changes []ChangeFile, previous string) string {
	var plans, notes []string
	for _, c := range changes {
		plans, notes = append(plans, c.Plan), append(notes, c.Notes)
	}
	rollback := "none, the first release of this line"
	if previous != "" {
		rollback = "`" + previous + "`"
	}
	return fmt.Sprintf("## %s — %s\n\nShipped: %s.\n\n%s\n\nRollback: %s.\n", tag, date, strings.Join(plans, ", "), strings.Join(notes, "\n\n"), rollback)
}

var heading = regexp.MustCompile(`(?m)^## `)

// insertSection puts the section before the newest one (the first "## " heading), or at the end when there is none.
func insertSection(changelog, s string) string {
	at := heading.FindStringIndex(changelog)
	if at == nil {
		return strings.TrimRight(changelog, "\n") + "\n\n" + s
	}
	return changelog[:at[0]] + s + "\n" + changelog[at[0]:]
}

// Make is the release the line makes from the change files in texts ({path in the repository: text}): nil when none
// waits. tags are the tags the repository has, changelog the line's changelog text, date its heading's YYYY-MM-DD.
func (l Line) Make(tags []string, texts map[string]string, changelog, date string) (*Made, error) {
	var changes []ChangeFile
	paths := make([]string, 0, len(texts))
	for p := range texts {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		if !l.IsChangeFile(p) {
			continue
		}
		if !utf8.ValidString(texts[p]) {
			return nil, ChangeFileError{p, "not UTF-8 text"}
		}
		c, err := ParseChangeFile(p, texts[p])
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	if len(changes) == 0 {
		return nil, nil
	}
	var got, plans, del []string
	for _, c := range changes {
		got, plans, del = append(got, c.Step), append(plans, c.Plan), append(del, c.Path)
	}
	tag, previous := l.NextTag(tags, got)
	rollback := previous
	if rollback == "" {
		rollback = "none (first release of this line)"
	}
	return &Made{Tag: tag, Previous: previous, Plans: plans, Changelog: insertSection(changelog, section(tag, date, changes, previous)),
		TagMessage: fmt.Sprintf("%s\n\nShips: %s.\nRollback target: %s.\n", tag, strings.Join(plans, ", "), rollback), Delete: del}, nil
}

func (l Line) newer(a, b string) bool {
	x, y := l.version(a), l.version(b)
	return slices.Compare(x[:], y[:]) > 0
}

// Newer says tag a is a newer release of the line than b.
func (l Line) Newer(a, b string) bool { return l.newer(a, b) }
