// Package gitfixture builds temporary git repositories with a local bare origin, for the plan tools' tests.
package gitfixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Project is a main checkout cloned from a bare origin, both under one temporary folder.
type Project struct {
	Root, Main, Origin string
}

// Git runs git in dir and fails the test on an error; it returns the trimmed output.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	out, err := command.New("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// Isolate keeps the machine's git configuration (a global credential helper, an identity) out of the test.
func Isolate(t testing.TB) {
	t.Helper()
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.invalid")
	}
}

// Write writes a file under dir, making its folders.
func Write(t testing.TB, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// New makes a main checkout on branch main whose first commit holds tracked, with a bare origin that has it.
// Names in untracked are written but not committed.
func New(t testing.TB, tracked, untracked map[string]string) Project {
	t.Helper()
	Isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := Project{Root: root, Main: filepath.Join(root, "dev"), Origin: filepath.Join(root, "origin.git")}
	Git(t, root, "init", "--bare", "-b", "main", p.Origin)
	Git(t, root, "init", "-b", "main", p.Main)
	for name, text := range tracked {
		Write(t, p.Main, name, text)
	}
	Git(t, p.Main, "add", "-A")
	Git(t, p.Main, "commit", "-m", "start")
	Git(t, p.Main, "remote", "add", "origin", p.Origin)
	Git(t, p.Main, "push", "origin", "main")
	for name, text := range untracked {
		Write(t, p.Main, name, text)
	}
	return p
}
