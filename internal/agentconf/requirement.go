package agentconf

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var requirementRe = regexp.MustCompile(`^(\^|~|>=)?v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Requirement is the release [agents] package asks for, with npm's rules: an exact version (1.2.3 or v1.2.3), or
// ^1.2.3, ~1.2.3 or >=1.2.3. The zero value asks for the latest release. Only release tags vX.Y.Z are ever compared,
// so a branch name or a partial version such as "1.x" has no meaning here and is refused.
type Requirement struct {
	op      string // "", "^", "~" or ">="; "" with a version is an exact one
	version [3]int
	any     bool
	text    string
}

// ParseRequirement reads the text of a package value (the caller names where it came from); empty means the latest release.
func ParseRequirement(s string) (Requirement, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Requirement{any: true}, nil
	}
	m := requirementRe.FindStringSubmatch(s)
	if m == nil {
		return Requirement{}, fmt.Errorf("%q is not a version (1.2.3 or v1.2.3) or a range (^1.2.3, ~1.2.3, >=1.2.3)", s)
	}
	r := Requirement{op: m[1], text: s}
	for i := range r.version {
		r.version[i], _ = strconv.Atoi(m[i+2])
	}
	return r, nil
}

// String is the requirement as written.
func (r Requirement) String() string { return r.text }

// Latest reports whether any release will do (the highest is taken).
func (r Requirement) Latest() bool { return r.any }

// Exact returns the one tag an exact version names.
func (r Requirement) Exact() (tag string, ok bool) {
	if r.any || r.op != "" {
		return "", false
	}
	return fmt.Sprintf("v%d.%d.%d", r.version[0], r.version[1], r.version[2]), true
}

// Matches reports whether a release tag vX.Y.Z meets the requirement.
func (r Requirement) Matches(tag string) bool {
	m := TagRe.FindStringSubmatch(tag)
	if m == nil {
		return false
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	if r.any {
		return true
	}
	switch r.op {
	case "":
		return v == r.version
	case ">=":
		return compare(v, r.version) >= 0
	case "~":
		return compare(v, r.version) >= 0 && compare(v, [3]int{r.version[0], r.version[1] + 1, 0}) < 0
	}
	// ^ holds the leftmost non-zero number: ^1.2.3 is below 2.0.0, ^0.1.3 below 0.2.0, ^0.0.3 is 0.0.3 alone.
	var upper [3]int
	switch {
	case r.version[0] > 0:
		upper = [3]int{r.version[0] + 1, 0, 0}
	case r.version[1] > 0:
		upper = [3]int{0, r.version[1] + 1, 0}
	default:
		upper = [3]int{0, 0, r.version[2] + 1}
	}
	return compare(v, r.version) >= 0 && compare(v, upper) < 0
}

func compare(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
