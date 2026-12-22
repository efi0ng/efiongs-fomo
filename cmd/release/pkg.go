package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// The package's rule: one version for the whole package, vX.Y.Z, written to CHANGELOG.md; change files are
// changes/<name>.md.

var releaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// lastVersion is the highest vX.Y.Z among tags by number (v0.10.0 is above v0.9.0); other tags are ignored. "0.0.0"
// with none.
func lastVersion(tags []string) string {
	best := [3]int{}
	for _, tag := range tags {
		m := releaseTag.FindStringSubmatch(tag)
		if m == nil {
			continue
		}
		var n [3]int
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+1])
		}
		if slices.Compare(n[:], best[:]) > 0 {
			best = n
		}
	}
	return fmt.Sprintf("%d.%d.%d", best[0], best[1], best[2])
}

// PackageRelease is what the package's release writes.
type PackageRelease struct {
	Tag        string
	Changelog  string // CHANGELOG.md with the new section
	Message    string // the commit message
	TagMessage string // the annotated tag's message
}

// PlanPackage decides a release: the version is the largest bump over the highest vX.Y.Z, the notes go on top of the
// changelog. No change file, a bad first line, no notes or a tag that exists refuses it.
func PlanPackage(changes []Change, tags []string, changelog string) (*PackageRelease, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("no change files: nothing to release")
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })
	largest, notes := Bump(0), []string{}
	for _, file := range changes {
		bump, text, err := parseChange("changes/"+file.Name, file, pyRepr)
		if err != nil {
			return nil, err
		}
		largest = max(largest, bump)
		notes = append(notes, text)
	}
	version, err := raise(lastVersion(tags), largest)
	if err != nil {
		return nil, err
	}
	tag, err := ensureUnpublished("v"+version, tags)
	if err != nil {
		return nil, err
	}
	joined := strings.Join(notes, "\n\n")
	section, err := withSection("package", "# Changelog\n", changelog, version, joined)
	if err != nil {
		return nil, err
	}
	return &PackageRelease{Tag: tag, Changelog: section, Message: "Release " + tag + "\n", TagMessage: tag + "\n\n" + joined + "\n"}, nil
}

// ensureUnpublished refuses a tag that exists. The next version is above every tag, so this holds only if tags is
// stale or odd; the workflow also asks origin before committing.
func ensureUnpublished(tag string, tags []string) (string, error) {
	if slices.Contains(tags, tag) {
		return "", fmt.Errorf("%s already exists: a release is never overwritten", tag)
	}
	return tag, nil
}

// preparePackage gathers the facts (files and tags), lets PlanPackage decide and writes the result.
func preparePackage(root, messageFile, tagMessageFile string) (string, error) {
	paths, err := filepath.Glob(filepath.Join(root, "changes", "*.md"))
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
	changelogFile := filepath.Join(root, "CHANGELOG.md")
	changelog, err := os.ReadFile(changelogFile)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	out, err := command.New("git", "-C", root, "tag", "--list").Output()
	if err != nil {
		return "", fmt.Errorf("git tag --list: %w", err)
	}
	release, err := PlanPackage(changes, strings.Fields(string(out)), string(changelog))
	if err != nil {
		return "", err
	}
	// The messages first: a refusal to write one leaves the change files for the next run.
	if err := os.WriteFile(messageFile, []byte(release.Message), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(tagMessageFile, []byte(release.TagMessage), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(changelogFile, []byte(release.Changelog), 0o644); err != nil {
		return "", err
	}
	for _, change := range changes {
		if err := os.Remove(filepath.Join(root, "changes", change.Name)); err != nil {
			return "", err
		}
	}
	return release.Tag, nil
}

// pyRepr is Python's repr of a string, as release.py's refusal showed it: single quotes, or double ones when the text
// holds a single quote and no double one.
func pyRepr(s string) string {
	q := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		q = `"`
	}
	r := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`, q, `\`+q)
	return q + r.Replace(s) + q
}

var bumpNames = []string{"MAJOR", "MINOR", "PATCH"}

// isPackageChangeFile is changes/<name>.md, directly under changes/.
func isPackageChangeFile(path string) bool {
	parts := strings.Split(path, "/")
	return len(parts) == 2 && parts[0] == "changes" && strings.HasSuffix(parts[1], ".md")
}

// packageProblems decides: changed is every path the pull request touches, bumps the added change files by path with
// their first line.
func (s *settings) packageProblems(changed []string, bumps map[string]string) []string {
	if !slices.ContainsFunc(changed, s.isPackagePath) {
		return []string{}
	}
	if len(bumps) == 0 {
		return []string{"the package changed, so changes/<name>.md must be added (first line MAJOR, MINOR or PATCH)"}
	}
	paths := make([]string, 0, len(bumps))
	for path := range bumps {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	problems := []string{}
	for _, path := range paths {
		if first := bumps[path]; !slices.Contains(bumpNames, first) {
			problems = append(problems, fmt.Sprintf("%s: first line is %s, not one of %s", path, pyRepr(first), strings.Join(bumpNames, ", ")))
		}
	}
	return problems
}

// checkPackage gathers the facts at the edge (git and the added files) and decides.
func (s *settings) checkPackage(root, base string) ([]string, error) {
	changed, err := git(root, "diff", "--name-only", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	added, err := git(root, "diff", "--name-only", "--diff-filter=A", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	bumps := map[string]string{}
	for _, path := range strings.Split(added, "\n") {
		path = strings.TrimSpace(path)
		if !isPackageChangeFile(path) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		first, _, _ := strings.Cut(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
		bumps[path] = strings.TrimSpace(first)
	}
	return s.packageProblems(strings.Split(changed, "\n"), bumps), nil
}
