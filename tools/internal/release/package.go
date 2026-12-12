package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PackageRelease is what a release of the workflow package writes.
type PackageRelease struct {
	Tag       string // workflow/vX.Y.Z
	Version   string
	Changelog string // workflow/CHANGELOG.md with the new section
	Notes     string
}

var packageTag = regexp.MustCompile(`^workflow/v(\d+\.\d+\.\d+)$`)

// latestPackageVersion is the highest version among the workflow/vX.Y.Z tags, "0.0.0" when there is none.
// Other tags (the tools' v0.*) are not read.
func latestPackageVersion(tags []string) string {
	best, bestParts := "0.0.0", [3]int{}
	for _, tag := range tags {
		m := packageTag.FindStringSubmatch(tag)
		if m == nil {
			continue
		}
		parts := [3]int{}
		for i, s := range strings.Split(m[1], ".") {
			parts[i], _ = strconv.Atoi(s)
		}
		if parts[0] > bestParts[0] || parts[0] == bestParts[0] && (parts[1] > bestParts[1] || parts[1] == bestParts[1] && parts[2] > bestParts[2]) {
			best, bestParts = m[1], parts
		}
	}
	return best
}

// PlanPackage decides the package's release from its change files: the version of its highest tag raised by the
// largest of them, their notes in the changelog. A version already in the changelog refuses it.
func PlanPackage(changelog string, changes []Change, tags []string) (*PackageRelease, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("no change files: nothing to release")
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })
	largest, notes := Bump(0), []string{}
	for _, file := range changes {
		bump, text, err := parseChange("workflow/changes", file)
		if err != nil {
			return nil, err
		}
		largest = max(largest, bump)
		notes = append(notes, text)
	}
	version, err := raise(latestPackageVersion(tags), largest)
	if err != nil {
		return nil, err
	}
	joined := strings.Join(notes, "\n\n")
	written, err := withSection("workflow", changelog, version, joined)
	if err != nil {
		return nil, err
	}
	return &PackageRelease{Tag: "workflow/v" + version, Version: version, Changelog: written, Notes: joined}, nil
}

// CommitMessage names the tag.
func (r *PackageRelease) CommitMessage() string { return "Release " + r.Tag + "\n" }

// TagMessage is the annotated tag's message: the package's name and version, then the notes.
func (r *PackageRelease) TagMessage() string {
	return "efiongs-fomo workflow " + r.Version + "\n\n" + r.Notes + "\n"
}

// preparePackage gathers the facts (the change files, the changelog, the tags), lets PlanPackage decide and writes
// the result: the changelog, the commit and tag messages, and the change files deleted.
func preparePackage(dir, messageFile, tagMessageFile string) (string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "changes", "*.md"))
	if err != nil {
		return "", err
	}
	var changes []Change
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		changes = append(changes, Change{Name: filepath.Base(path), Content: string(content)})
	}
	changelog, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	out, err := exec.Command("git", "-C", dir, "tag", "--list", "workflow/v*").Output()
	if err != nil {
		return "", fmt.Errorf("git tag --list: %w", err)
	}
	release, err := PlanPackage(string(changelog), changes, strings.Fields(string(out)))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(release.Changelog), 0o644); err != nil {
		return "", err
	}
	for _, change := range changes {
		if err := os.Remove(filepath.Join(dir, "changes", change.Name)); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(messageFile, []byte(release.CommitMessage()), 0o644); err != nil {
		return "", err
	}
	return release.Tag, os.WriteFile(tagMessageFile, []byte(release.TagMessage()), 0o644)
}
