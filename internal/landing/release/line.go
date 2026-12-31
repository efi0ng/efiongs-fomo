// Package release makes a project's releases from its change files, and serves a request for one. A project's
// release lines are its own (the [daemon] table of its factory.toml): the Factory names none. This is apart from
// cmd/release, which makes the Factory's own.
package release

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// When a line is made.
const (
	// AtLanding makes the line's release after a landing that brings in one of its change files.
	AtLanding = "landing"
	// OnRequest makes it only for a request (a `release-request` tag on GitHub).
	OnRequest = "request"
)

// Line is one line of a project's releases: the tags it makes (Prefix, then a version of three numbers), the folder
// of change files, the changelog that holds the notes, and the paths whose change needs a change file.
type Line struct {
	Name      string `toml:"name"`
	Prefix    string `toml:"prefix"`
	Changes   string `toml:"changes"`
	Changelog string `toml:"changelog"`
	TouchedBy string `toml:"touched_by"`
	When      string `toml:"when"`
	// FullPass (optional, for a line made on request) says the line releases only a commit whose tree has a full pass on
	// record (package passes). Its changelog is a .md file, so the release commit changes documentation alone.
	FullPass bool `toml:"full_pass"`
}

var number = `(?:0|[1-9][0-9]*)`

// Pattern matches exactly the tags of the line.
func (l Line) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(l.Prefix) + number + `\.` + number + `\.` + number + `$`)
}

func (l Line) touched() *regexp.Regexp { return regexp.MustCompile(`^(?:` + l.TouchedBy + `)`) }

// Validate refuses a line that cannot work, naming the key.
func (l Line) Validate() error {
	for _, k := range [][2]string{{"name", l.Name}, {"prefix", l.Prefix}, {"changes", l.Changes}, {"changelog", l.Changelog}, {"touched_by", l.TouchedBy}, {"when", l.When}} {
		if strings.TrimSpace(k[1]) == "" {
			return fmt.Errorf("[[daemon.release]] %s: %s is missing or empty", l.Name, k[0])
		}
	}
	if l.When != AtLanding && l.When != OnRequest {
		return fmt.Errorf("[[daemon.release]] %s: when must be %q or %q, not %q", l.Name, AtLanding, OnRequest, l.When)
	}
	if l.FullPass && l.When != OnRequest {
		return fmt.Errorf("[[daemon.release]] %s: full_pass is only for a line with when = %q, not %q", l.Name, OnRequest, l.When)
	}
	if l.FullPass && path.Ext(l.Changelog) != ".md" {
		return fmt.Errorf("[[daemon.release]] %s: changelog must be a .md file on a line with full_pass = true, not %q", l.Name, l.Changelog)
	}
	for _, k := range [][2]string{{"changes", l.Changes}, {"changelog", l.Changelog}} {
		if clean := path.Clean(k[1]); path.IsAbs(k[1]) || clean != k[1] || strings.HasPrefix(clean, "..") || strings.Contains(k[1], `\`) {
			return fmt.Errorf("[[daemon.release]] %s: %s must be a clean path inside the repository, not %q", l.Name, k[0], k[1])
		}
	}
	if _, err := regexp.Compile(`^(?:` + l.TouchedBy + `)`); err != nil {
		return fmt.Errorf("[[daemon.release]] %s: touched_by is not a regular expression: %v", l.Name, err)
	}
	return nil
}

// ValidateLines refuses a set of lines that cannot work together: a name or a prefix twice, or two lines made on
// request (a request names no line).
func ValidateLines(lines []Line) error {
	names, prefixes, requests := map[string]bool{}, map[string]bool{}, 0
	for _, l := range lines {
		if err := l.Validate(); err != nil {
			return err
		}
		if names[l.Name] || prefixes[l.Prefix] {
			return fmt.Errorf("[[daemon.release]] %s: the name or the prefix %q is used by another line", l.Name, l.Prefix)
		}
		names[l.Name], prefixes[l.Prefix] = true, true
		if l.When == OnRequest {
			requests++
		}
	}
	if requests > 1 {
		return fmt.Errorf("[[daemon.release]] at most one line is made on request, not %d", requests)
	}
	return nil
}

// RequestLine is the line made on request, if the project has one.
func RequestLine(lines []Line) (Line, bool) {
	for _, l := range lines {
		if l.When == OnRequest {
			return l, true
		}
	}
	return Line{}, false
}

// MissingChangeFiles are the change files a branch lacks: changed is the repository paths it changes, plan its slug.
// One path for each line whose code it touches without adding its own <changes>/<plan>.md.
func MissingChangeFiles(lines []Line, changed []string, plan string) []string {
	changed = slices.Clone(changed)
	for i, c := range changed {
		changed[i] = strings.ReplaceAll(strings.TrimSpace(c), `\`, "/")
	}
	var missing []string
	for _, l := range lines {
		want := l.Changes + "/" + plan + ".md"
		touched, has := false, false
		for _, c := range changed {
			touched = touched || l.touched().MatchString(c)
			has = has || c == want
		}
		if touched && !has {
			missing = append(missing, want)
		}
	}
	return missing
}

// NeedsFullPass says a line of the project releases only what has a full pass.
func NeedsFullPass(lines []Line) bool {
	return slices.ContainsFunc(lines, func(l Line) bool { return l.FullPass })
}
