package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// settingsFile is the rule a repository commits at its root. Without a readable one every command refuses and writes
// nothing: never one repository's rule for the other, which could tag the package v0.<date>.N and skew every later
// version.
const settingsFile = "release.toml"

// The two rules.
const (
	// kindTools is the suite's: each tool under cmd/ has its own version, change files changes/<tool>/<name>.md and
	// a source hash; a release is the dated tag v0.YYYYMMDD.N.
	kindTools = "tools"
	// kindPackage is the package's: the paths below make up the package, change files are changes/<name>.md, and a
	// release is one version vX.Y.Z with a CHANGELOG.md.
	kindPackage = "package"
)

// settings is release.toml:
//
//	kind = "tools"
//
//	kind = "package"
//	paths = ["skills/", "agents/", "docs/templates/", "package.json"]
//
// A path ending in "/" is a folder prefix; any other is one file.
type settings struct {
	Kind  string   `toml:"kind"`
	Paths []string `toml:"paths"`
}

// loadSettings reads release.toml under root and refuses what it cannot read or does not know.
func loadSettings(root string) (*settings, error) {
	path := filepath.Join(root, settingsFile)
	var s settings
	meta, err := toml.DecodeFile(path, &s)
	if err != nil {
		return nil, exitError{fmt.Errorf("cannot read %s: %v", path, err), exitUsage}
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return nil, exitError{fmt.Errorf("%s: unknown key %s", path, keys[0]), exitUsage}
	}
	switch {
	case s.Kind != kindTools && s.Kind != kindPackage:
		return nil, exitError{fmt.Errorf("%s: kind must be %q or %q, not %q", path, kindTools, kindPackage, s.Kind), exitUsage}
	case s.Kind == kindPackage && len(s.Paths) == 0:
		return nil, exitError{fmt.Errorf("%s: kind %q needs paths", path, kindPackage), exitUsage}
	case s.Kind == kindTools && len(s.Paths) > 0:
		return nil, exitError{fmt.Errorf("%s: kind %q takes no paths", path, kindTools), exitUsage}
	}
	return &s, nil
}

// isPackagePath reports whether path (slash-separated) is part of the package.
func (s *settings) isPackagePath(path string) bool {
	for _, p := range s.Paths {
		if p == path || strings.HasSuffix(p, "/") && strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// prepare makes the release of the rule: it returns the tag.
func (s *settings) prepare(root, date, messageFile, tagMessageFile string) (string, error) {
	if s.Kind == kindPackage {
		return preparePackage(root, messageFile, tagMessageFile)
	}
	return prepareSuite(root, date, messageFile, tagMessageFile)
}

// check names what a pull request changed without the change file the rule asks for.
func (s *settings) check(root, base string) ([]string, error) {
	if s.Kind == kindPackage {
		return s.checkPackage(root, base)
	}
	return checkSuite(root, base)
}
