// Package update is how the Monitor installs itself and keeps itself and the Factory's package current: its releases sit side by side in
// its own folder (a running program is never overwritten), the newest three are kept, and a swap to another release ends the old window,
// starts the new program and starts the old one again when the new one does not say its window is up. Every outside effect is a field,
// so the rules run in a test with none.
package update

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Kept is how many releases the Monitor's folder holds.
const Kept = 3

// tagRe is a release tag, v0.YYYYMMDD.N.
var tagRe = regexp.MustCompile(`^v0\.(\d{8})\.(0|[1-9]\d*)$`)

// ValidTag says whether tag is a release tag: a program built any other way (a checkout's build) is never installed or swapped to.
func ValidTag(tag string) bool { return tagRe.MatchString(tag) }

// older says whether release a is before release b (date, then the day's number); both are valid tags.
func older(a, b string) bool {
	x, y := tagRe.FindStringSubmatch(a), tagRe.FindStringSubmatch(b)
	if x[1] != y[1] {
		return x[1] < y[1]
	}
	// The day's number has no leading zero (tagRe), so a shorter one is smaller and equal lengths compare as text: exact at any length.
	if len(x[2]) != len(y[2]) {
		return len(x[2]) < len(y[2])
	}
	return x[2] < y[2]
}

// Store is the Monitor's releases: <Dir>/releases/<tag>/monitor[.exe].
type Store struct {
	Dir  string
	GOOS string
}

func (s Store) name() string {
	if s.GOOS == "windows" {
		return "monitor.exe"
	}
	return "monitor"
}

// File is where release tag's program is.
func (s Store) File(tag string) string { return filepath.Join(s.Dir, "releases", tag, s.name()) }

// Tags are the releases that have their program here, oldest first.
func (s Store) Tags() []string {
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "releases"))
	var tags []string
	for _, e := range entries {
		if _, err := os.Stat(s.File(e.Name())); err == nil && ValidTag(e.Name()) {
			tags = append(tags, e.Name())
		}
	}
	slices.SortFunc(tags, func(a, b string) int {
		switch {
		case older(a, b):
			return -1
		case older(b, a):
			return 1
		}
		return 0
	})
	return tags
}

// Previous is the release before tag in the store, "" when there is none.
func (s Store) Previous(tag string) string {
	prev := ""
	for _, t := range s.Tags() {
		if ValidTag(tag) && older(t, tag) {
			prev = t
		}
	}
	return prev
}

// Trim removes the releases beyond the newest Kept; the ones named in keep stay whatever their age (the running one, the one just left).
// A folder that cannot be removed (a program still running from it) is left for the next run.
func (s Store) Trim(keep ...string) {
	tags := s.Tags()
	for len(tags) > Kept {
		if !slices.Contains(keep, tags[0]) {
			_ = os.RemoveAll(filepath.Dir(s.File(tags[0])))
		}
		tags = tags[1:]
	}
}

// Short is a tag without its "v0." for words that say a release.
func Short(tag string) string { return strings.TrimPrefix(tag, "v0.") }
