package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// Entry is the Monitor's way in for the user: the Start menu entry on Windows, the app in the user's Applications folder on a Mac. Where
// there is none (Linux has no window) Path says so.
type Entry struct {
	Stamp string // what Make writes, in a short string; empty where a rewrite is never needed
	Path  func() (path string, ok bool)
	Make  func(path, exe string) error
}

// Ensure makes the entry point at exe, and says whether it changed anything: an entry that is there and already points at exe, made
// with the same Stamp, is left as it is. marker is a file in the Monitor's folder that remembers what the entry points at and its stamp.
func (e Entry) Ensure(marker, exe string) (changed bool, err error) {
	path, ok := e.Path()
	if !ok {
		return false, nil
	}
	want := exe
	if e.Stamp != "" {
		want += "\n" + e.Stamp
	}
	if had, _ := os.ReadFile(marker); string(had) == want {
		if _, err := os.Stat(path); err == nil {
			return false, nil
		}
	}
	if err := e.Make(path, exe); err != nil {
		return false, fmt.Errorf("the way in (%s) was not made: %w", path, err)
	}
	return true, os.WriteFile(marker, []byte(want), 0o600)
}

// Installer puts the running program in the Monitor's folder under its release and gives it a way in.
type Installer struct {
	Store Store
	Entry Entry
	Exe   string // the running program
	Tag   string // its release
	Start func(program string) error
}

func (i Installer) marker() string { return filepath.Join(i.Store.Dir, "entry") }

// FileSHA256 is the sha256 of a file, in hex.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Place copies src to the release's place unless it is already there. A program that runs from there is renamed aside, never overwritten.
func (s Store) Place(tag, src string) (changed bool, err error) {
	want, err := FileSHA256(src)
	if err != nil {
		return false, err
	}
	return launcher.Place(src, s.File(tag), want)
}

// Install is `monitor install`: the program goes to its release's place, the way in points at it, and the program starts. Run again, with
// both already so, it changes nothing and starts nothing. It returns what it did, in a line.
func (i Installer) Install() (string, error) {
	if !ValidTag(i.Tag) {
		return "", fmt.Errorf("this Monitor is not a release (%s): only a released build is installed", i.Tag)
	}
	placed, err := i.Store.Place(i.Tag, i.Exe)
	if err != nil {
		return "", fmt.Errorf("copying the program to %s: %w", i.Store.File(i.Tag), err)
	}
	pointed, err := i.Entry.Ensure(i.marker(), i.Store.File(i.Tag))
	if err != nil {
		return "", err
	}
	if !placed && !pointed {
		return fmt.Sprintf("Monitor %s is already installed at %s", i.Tag, i.Store.File(i.Tag)), nil
	}
	if err := i.Start(i.Store.File(i.Tag)); err != nil {
		return "", fmt.Errorf("installed, but the program did not start: %w", err)
	}
	return fmt.Sprintf("Installed Monitor %s at %s and started it", i.Tag, i.Store.File(i.Tag)), nil
}

// Repoint is the way in after a swap: it follows the release now running.
func (i Installer) Repoint(exe string) error {
	_, err := i.Entry.Ensure(i.marker(), exe)
	return err
}
