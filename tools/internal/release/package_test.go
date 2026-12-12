package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestThePackageLineRaisesFromItsOwnTagsOnlyAndNeverWritesAVersionTwice(t *testing.T) {
	tags := []string{"v0.20261128.3", "workflow/v0.1.0", "workflow/v0.10.0", "workflow/v0.9.0", "workflow/vnext"}
	release, err := PlanPackage("# workflow changelog\n", []Change{{"b.md", "PATCH\nFixed."}, {"a.md", "MINOR\nAdded."}}, tags)
	if err != nil {
		t.Fatal(err)
	}
	if release.Tag != "workflow/v0.11.0" || release.Notes != "Added.\n\nFixed." || !strings.Contains(release.Changelog, "## 0.11.0\n\nAdded.") {
		t.Errorf("got %+v", release)
	}
	if first, _ := PlanPackage("", []Change{{"a.md", "MINOR\nFirst."}}, []string{"v0.20261128.3"}); first == nil || first.Tag != "workflow/v0.1.0" {
		t.Errorf("the first release, with a tool tag present: %+v", first)
	}
	if _, err := PlanPackage("# workflow changelog\n\n## 0.1.0\n\nx\n", []Change{{"a.md", "MINOR\nAgain."}}, nil); err == nil || !strings.Contains(err.Error(), "never made twice") {
		t.Errorf("a version already released was written again: %v", err)
	}
	if _, err := PlanPackage("", nil, tags); err == nil {
		t.Error("a release with no change files")
	}
	if got, _ := nextTag("20261128", []string{"workflow/v0.20261128.9", "workflow/v0.1.0"}); got != "v0.20261128.0" {
		t.Errorf("the tool line counted a package tag: %s", got)
	}
}

func TestPreparePackageWritesTheChangelogDeletesTheChangeFilesAndNamesTheTag(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "workflow")
	write(t, filepath.Join(dir, "changes/plan.md"), "MINOR\n\nThe first package.\n")
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@users.noreply.github.com", "commit", "-q", "--allow-empty", "-m", "x"},
		{"tag", "v0.20261128.0"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	message, tagMessage := filepath.Join(t.TempDir(), "msg"), filepath.Join(t.TempDir(), "tag")
	tag, err := preparePackage(dir, message, tagMessage)
	if err != nil || tag != "workflow/v0.1.0" {
		t.Fatalf("tag %q, %v", tag, err)
	}
	if got := read(t, filepath.Join(dir, "CHANGELOG.md")); got != "# workflow changelog\n\n## 0.1.0\n\nThe first package.\n" {
		t.Errorf("CHANGELOG.md %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "changes/plan.md")); !os.IsNotExist(err) {
		t.Errorf("the change file is still there: %v", err)
	}
	if got := read(t, message); got != "Release workflow/v0.1.0\n" {
		t.Errorf("commit message %q", got)
	}
	if got := read(t, tagMessage); got != "efiongs-fomo workflow 0.1.0\n\nThe first package.\n" {
		t.Errorf("tag message %q", got)
	}
}
