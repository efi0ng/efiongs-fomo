// Package changefile reads a change file: the first line is MAJOR, MINOR or PATCH, the rest the notes for whoever
// installs or deploys. The release and the change-file check read them alike.
package changefile

import (
	"fmt"
	"strings"
)

// Bump is how far a change file raises its tool's or package's version.
type Bump int

const (
	Patch Bump = iota + 1
	Minor
	Major
)

var bumps = map[string]Bump{"PATCH": Patch, "MINOR": Minor, "MAJOR": Major}

// Parse reads the file called name (shown in errors as where/name) with the given content.
func Parse(where, name, content string) (Bump, string, error) {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	first, rest, _ := strings.Cut(text, "\n")
	bump, ok := bumps[strings.TrimSpace(first)]
	if !ok {
		return 0, "", fmt.Errorf("%s/%s: the first line must be MAJOR, MINOR or PATCH, not %q", where, name, first)
	}
	notes := strings.TrimSpace(rest)
	if notes == "" {
		return 0, "", fmt.Errorf("%s/%s: no notes after the first line", where, name)
	}
	return bump, notes, nil
}
