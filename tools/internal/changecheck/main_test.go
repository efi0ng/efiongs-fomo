package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDecide(t *testing.T) {
	before := map[string]string{"alpha": "a1", "beta": "b1"}
	changed := func(tool string) string {
		return tool + ": its source changed in this pull request, so changes/" + tool + "/<name>.md must be added"
	}
	for name, c := range map[string]struct {
		head, before map[string]string
		added        map[string]bool
		want         []string
	}{
		"unchanged needs no file":          {map[string]string{"alpha": "a1", "beta": "b1"}, before, nil, []string{}},
		"changed without a file fails":     {map[string]string{"alpha": "a2", "beta": "b1"}, before, nil, []string{changed("alpha")}},
		"changed with its file passes":     {map[string]string{"alpha": "a2", "beta": "b1"}, before, map[string]bool{"alpha": true}, []string{}},
		"another tool's file is no help":   {map[string]string{"alpha": "a2", "beta": "b1"}, before, map[string]bool{"beta": true}, []string{changed("alpha")}},
		"a shared change names every tool": {map[string]string{"alpha": "a2", "beta": "b2"}, before, nil, []string{changed("alpha"), changed("beta")}},
		"a new tool needs a file":          {map[string]string{"alpha": "a1", "beta": "b1", "gamma": "g1"}, before, nil, []string{"gamma: it is new, so changes/gamma/<name>.md must be added"}},
		"a new tool with its file passes":  {map[string]string{"alpha": "a1", "gamma": "g1"}, before, map[string]bool{"gamma": true}, []string{}},
		"a removed tool needs nothing":     {map[string]string{"alpha": "a1"}, before, nil, []string{}},
	} {
		if got := decide(c.head, c.before, c.added, "changes"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestOnlyAddedMarkdownFilesDirectlyUnderChangesToolCount(t *testing.T) {
	names := "changes/map-check/initial.md\nchanges/other/deep/x.md\nchanges/readme.md\nchanges/x/notes.txt\ncmd/map-check/main.go\n"
	got := addedChangeFiles(strings.Split(names, "\n"))
	if want := map[string]bool{"map-check": true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func write(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitOK(t *testing.T, root string, args ...string) {
	t.Helper()
	full := append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commit(t *testing.T, root, message string) {
	t.Helper()
	gitOK(t, root, "add", "-A")
	gitOK(t, root, "commit", "-q", "-m", message)
}

// One real run on a throwaway repository, with the module at its root and in a tools/ subfolder: a branch that edits
// the package tools a and b import, adds tool c with its change file, and then adds change files for a and b.
func TestRunComparesTheBranchWithItsMergeBase(t *testing.T) {
	for name, folder := range map[string]string{"module at the root": "", "module in tools/": "tools"} {
		t.Run(name, func(t *testing.T) { runComparesTheBranchWithItsMergeBase(t, folder) })
	}
}

func runComparesTheBranchWithItsMergeBase(t *testing.T, folder string) {
	repo := t.TempDir()
	root := filepath.Join(repo, folder)
	write(t, root, "go.mod", "module example.test/m\n\ngo 1.21\n")
	for _, tool := range []string{"a", "b"} {
		write(t, root, "cmd/"+tool+"/main.go", "package main\n\nimport \"example.test/m/internal/shared\"\n\nfunc main() { shared.S() }\n")
	}
	write(t, root, "internal/shared/s.go", "package shared\n\nfunc S() {}\n")
	gitOK(t, repo, "init", "-q", "-b", "main")
	commit(t, repo, "base")
	gitOK(t, repo, "checkout", "-q", "-b", "pr")
	write(t, root, "internal/shared/s.go", "package shared\n\nfunc S() { _ = 1 }\n")
	write(t, root, "cmd/c/main.go", "package main\n\nfunc main() {}\n")
	write(t, root, "changes/c/new.md", "MINOR\n")
	commit(t, repo, "change")
	got, err := run(root, "main")
	changes := filepath.ToSlash(filepath.Join(folder, "changes"))
	want := []string{
		"a: its source changed in this pull request, so " + changes + "/a/<name>.md must be added",
		"b: its source changed in this pull request, so " + changes + "/b/<name>.md must be added",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	write(t, root, "changes/a/x.md", "PATCH\n")
	write(t, root, "changes/b/x.md", "PATCH\n")
	commit(t, repo, "files")
	if got, err := run(root, "main"); err != nil || len(got) != 0 {
		t.Fatalf("with files: %q, %v", got, err)
	}
}

func TestPackageChangeFile(t *testing.T) {
	file := "workflow/changes/x.md"
	good := map[string]string{file: "MINOR\nA skill changed.\n"}
	for name, c := range map[string]struct {
		changed []string
		added   map[string]string
		want    int
	}{
		"a skill changed without a file fails": {[]string{"workflow/skills/a/SKILL.md"}, nil, 1},
		"a skill changed with a file passes":   {[]string{"workflow/skills/a/SKILL.md", file}, good, 0},
		"tests, changelog and files need none": {[]string{"workflow/tests/t.py", "workflow/CHANGELOG.md", "workflow/changes/old.md", "tools/x.go"}, nil, 0},
		"a file with no bump line fails":       {[]string{file}, map[string]string{file: "Fixed a thing\n"}, 1},
	} {
		if got := decidePackage("workflow", c.changed, c.added); len(got) != c.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}
