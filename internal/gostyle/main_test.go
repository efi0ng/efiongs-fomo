package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Claim: unformatted names each Go file gofmt would change, a folder or a space in its path included, and no other.
func TestUnformattedNamesTheFilesGofmtWouldChange(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clean.go", "package p\n\nfunc F() int { return 1 }\n")
	write("messy.go", "package p\nfunc G( ) int {return 2}\n")
	write("sub dir/messy.go", "package q\nvar  X = 1\n")
	got, err := unformatted(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"messy.go", filepath.Join("sub dir", "messy.go")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Claim: a formatted tree has nothing to name.
func TestUnformattedIsEmptyOnAFormattedTree(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.go"), []byte("package p\n\nvar X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := unformatted(root)
	if err != nil || len(got) != 0 {
		t.Errorf("got %q, %v; want nothing", got, err)
	}
}

// Claim: a file gofmt cannot parse stops the check instead of passing it.
func TestUnformattedFailsOnAFileGofmtCannotParse(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "bad.go"), []byte("package p\nfunc {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := unformatted(root); err == nil {
		t.Error("a file gofmt cannot parse passed")
	}
}
