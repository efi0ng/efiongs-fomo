package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// packageRule is the package's settings, as the package commits them.
func packageRule() *settings {
	return &settings{Kind: kindPackage, Paths: []string{"skills/", "agents/", "docs/templates/", "package.json"}}
}

func TestPackageVersionIsTheLargestBumpOverTheHighestTagByNumber(t *testing.T) {
	changes := []Change{{"a.md", "PATCH\nFix a.\n"}, {"b.md", "MINOR\nAdd b.\n"}}
	for _, c := range []struct {
		changes []Change
		tags    []string
		want    string
	}{
		{changes, []string{"v0.9.0", "v0.10.0", "v0.2.0", "latest", "v1.0"}, "v0.11.0"},
		{[]Change{{"a.md", "MAJOR\nBreak.\n"}}, nil, "v1.0.0"},
		{[]Change{{"a.md", "PATCH\nFix.\n"}}, []string{"v0.1.0"}, "v0.1.1"},
	} {
		if r, err := PlanPackage(c.changes, c.tags, ""); err != nil || r.Tag != c.want {
			t.Errorf("tags %q: got %+v, %v; want %s", c.tags, r, err, c.want)
		}
	}
}

func TestPackageChangelogSectionGoesAboveTheOlderOnesAndTheTagMessageStartsWithTheNotes(t *testing.T) {
	first, err := PlanPackage([]Change{{"a.md", "MINOR\nFirst.\n"}}, nil, "")
	if err != nil || first.Changelog != "# Changelog\n\n## 0.1.0\n\nFirst.\n" || first.Message != "Release v0.1.0\n" {
		t.Fatalf("got %+v, %v", first, err)
	}
	next, err := PlanPackage([]Change{{"b.md", "PATCH\nSecond.\n\nMore.\n"}}, []string{"v0.1.0"}, first.Changelog)
	if err != nil || next.Changelog != "# Changelog\n\n## 0.1.1\n\nSecond.\n\nMore.\n\n## 0.1.0\n\nFirst.\n" || !strings.HasPrefix(next.TagMessage, "v0.1.1\n\nSecond.") {
		t.Fatalf("got %+v, %v", next, err)
	}
}

func TestPackageReleaseRefusesBeforeAnythingIsWritten(t *testing.T) {
	for _, c := range []struct {
		changes []Change
		tags    []string
		why     string
	}{
		{nil, []string{"v0.1.0"}, "no change files"},
		{[]Change{{"a.md", "minor\nNotes.\n"}}, nil, "changes/a.md: the first line must be MAJOR, MINOR or PATCH, not 'minor'"},
		{[]Change{{"a.md", "MINOR\n"}}, nil, "no notes"},
		{[]Change{{"a.md", "MINOR\nNotes.\n"}, {"b.md", "BIG\nNotes.\n"}}, nil, "changes/b.md: the first line must be MAJOR, MINOR or PATCH, not 'BIG'"},
	} {
		if _, err := PlanPackage(c.changes, c.tags, ""); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%v: got %v, want %q", c.changes, err, c.why)
		}
	}
	if _, err := ensureUnpublished("v0.1.0", []string{"v0.1.0"}); err == nil || !strings.Contains(err.Error(), "never overwritten") {
		t.Errorf("an existing tag: %v", err)
	}
	if tag, err := ensureUnpublished("v0.1.1", []string{"v0.1.0"}); err != nil || tag != "v0.1.1" {
		t.Errorf("a new tag: %q, %v", tag, err)
	}
}

func gitIn(t *testing.T, root string, args ...string) {
	t.Helper()
	full := append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@users.noreply.github.com"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestPreparePackageReadsCRLFWritesLFAndALaterRunWithNoChangeFileRefuses(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "changes/x.md"), "MINOR\r\nNotes.\r\n")
	write(t, filepath.Join(root, "CHANGELOG.md"), "# Changelog\r\n\r\n## 0.0.1\r\n\r\nOld.\r\n")
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "x")
	gitIn(t, root, "tag", "v0.0.1")
	message, tagMessage := filepath.Join(t.TempDir(), "m"), filepath.Join(t.TempDir(), "t")
	tag, err := preparePackage(root, message, tagMessage)
	if err != nil || tag != "v0.1.0" {
		t.Fatalf("got %q, %v", tag, err)
	}
	if left, _ := filepath.Glob(filepath.Join(root, "changes", "*.md")); len(left) != 0 {
		t.Errorf("change files left: %v", left)
	}
	if got := read(t, filepath.Join(root, "CHANGELOG.md")); got != "# Changelog\n\n## 0.1.0\n\nNotes.\n\n## 0.0.1\n\nOld.\n" {
		t.Errorf("CHANGELOG.md %q", got)
	}
	if got := read(t, tagMessage); got != "v0.1.0\n\nNotes.\n" {
		t.Errorf("tag message %q", got)
	}
	gitIn(t, root, "tag", tag)
	if _, err := preparePackage(root, message, tagMessage); err == nil || !strings.Contains(err.Error(), "no change files") {
		t.Errorf("the release commit's own push: %v", err)
	}
}

func TestPackageChangeCheckRule(t *testing.T) {
	rule := packageRule()
	missing := "the package changed, so changes/<name>.md must be added (first line MAJOR, MINOR or PATCH)"
	for name, c := range map[string]struct {
		changed []string
		bumps   map[string]string
		want    []string
	}{
		"a skill without a file":      {[]string{"skills/efiongs-fomo-map/SKILL.md"}, nil, []string{missing}},
		"a lower-case first line":     {[]string{"agents/a.md", "changes/x.md"}, map[string]string{"changes/x.md": "minor"}, []string{"changes/x.md: first line is 'minor', not one of MAJOR, MINOR, PATCH"}},
		"an empty first line":         {[]string{"docs/templates/factory.toml", "changes/x.md"}, map[string]string{"changes/x.md": ""}, []string{"changes/x.md: first line is '', not one of MAJOR, MINOR, PATCH"}},
		"a patch file passes":         {[]string{"skills/efiongs-fomo-map/SKILL.md", "changes/x.md"}, map[string]string{"changes/x.md": "PATCH"}, []string{}},
		"a template with a minor":     {[]string{"docs/templates/AGENTS.md", "changes/x.md"}, map[string]string{"changes/x.md": "MINOR"}, []string{}},
		"package.json is the package": {[]string{"package.json"}, nil, []string{missing}},
		"outside the package":         {[]string{"README.md", "tests/test_headers.py", "package.jsonx"}, nil, []string{}},
	} {
		if got := rule.packageProblems(c.changed, c.bumps); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	if isPackageChangeFile("changes/x/y.md") || isPackageChangeFile("changes/x.txt") || !isPackageChangeFile("changes/x.md") {
		t.Error("only changes/<name>.md is a change file")
	}
}

// One real run on a throwaway repository: the package changes with and without its change file.
func TestPackageChangeCheckComparesTheBranchWithItsMergeBase(t *testing.T) {
	root := t.TempDir()
	writeAt(t, root, "skills/a/SKILL.md", "a\n")
	gitOK(t, root, "init", "-q", "-b", "main")
	commit(t, root, "base")
	gitOK(t, root, "checkout", "-q", "-b", "pr")
	writeAt(t, root, "skills/a/SKILL.md", "b\n")
	commit(t, root, "change")
	got, err := packageRule().checkPackage(root, "main")
	if err != nil || len(got) != 1 || !strings.HasPrefix(got[0], "the package changed") {
		t.Fatalf("got %q, %v", got, err)
	}
	writeAt(t, root, "changes/x.md", "PATCH\r\nNotes.\n")
	commit(t, root, "file")
	if got, err := packageRule().checkPackage(root, "main"); err != nil || len(got) != 0 {
		t.Fatalf("with a file: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "changes/x.md")); err != nil {
		t.Fatal(err)
	}
}
