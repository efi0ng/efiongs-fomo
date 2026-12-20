package privatefile_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// A file written in a folder that is not there yet replaces the old one whole, and
// leaves no staged copy behind.
func TestAFileIsWrittenWholeInPrivateAndLeavesNoStage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logins", "agent.json")
	for _, text := range []string{"first", "second, longer"} {
		if err := privatefile.Write(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != text {
			t.Fatalf("the file holds %q, want %q", got, text)
		}
	}
	if got := names(t, filepath.Dir(path)); len(got) != 1 {
		t.Errorf("the folder holds %v, want the file alone", got)
	}
}

// A file changed since it was read is not written over; one that is unchanged is, and a missing file counts as the empty one.
func TestAFileChangedSinceItWasReadIsNotWrittenOver(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.env")
	if err := privatefile.WriteUnchanged(path, []byte("A=1\n"), privatefile.Absent); err != nil {
		t.Fatalf("a missing file is the empty one: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "empty.env")
	absent, err := privatefile.Take(empty)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(empty, nil, 0o600); err != nil { // a file that appeared, even an empty one, is a change from absent
		t.Fatal(err)
	}
	if err := privatefile.WriteUnchanged(empty, []byte("ours"), absent); !errors.Is(err, privatefile.ErrChanged) {
		t.Fatalf("over an empty file that appeared: %v", err)
	}
	read, err := privatefile.Take(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("A=2\n"), 0o600); err != nil { // someone else's change after the read
		t.Fatal(err)
	}
	err = privatefile.WriteUnchanged(path, []byte("A=3\n"), read)
	if !errors.Is(err, privatefile.ErrChanged) {
		t.Fatalf("error %v, want ErrChanged", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "A=2\n" {
		t.Errorf("the file holds %q: the other change was lost", got)
	}
	if got := names(t, dir); len(got) != 1 {
		t.Errorf("the folder holds %v: the refused write left its stage", got)
	}
	if err := privatefile.WriteUnchanged(path, []byte("A=3\n"), mustTake(t, path)); err != nil {
		t.Errorf("an unchanged file is refused: %v", err)
	}

	// A file that appeared since a read of its absence (a key made once) is never written over.
	gone := filepath.Join(dir, "key")
	if err := os.WriteFile(gone, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := privatefile.WriteUnchanged(gone, []byte("ours"), privatefile.Absent); !errors.Is(err, privatefile.ErrChanged) {
		t.Fatalf("error %v, want ErrChanged", err)
	}
	if got, _ := os.ReadFile(gone); string(got) != "theirs" {
		t.Errorf("the file holds %q", got)
	}
}

func mustTake(t *testing.T, path string) privatefile.Snapshot {
	t.Helper()
	s, err := privatefile.Take(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
