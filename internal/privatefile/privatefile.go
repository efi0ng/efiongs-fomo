// Package privatefile writes files only their user may read (a login, a key): the one writer for the computer's side.
// A file is staged beside its place with its final rights before any content is written, then renamed over the old
// one, so no other user ever reads it, staged or in place, and a reader never sees half of it. On Windows the rights
// are an access list of one entry, the user's: a mode means nothing there.
package privatefile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrChanged says a file is no longer what it was when it was read: nothing was written.
var ErrChanged = errors.New("the file changed since it was read")

// Snapshot is what a file held when it was read: a checksum of its content, or Absent for a file that is not there.
type Snapshot [sha256.Size]byte

// Absent is the snapshot of a file that is not there: no content has this checksum, so a file that appears, empty or not, is a change.
var Absent Snapshot

// Take reads path's snapshot.
func Take(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Absent, nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("read %s: %w", path, errors.Unwrap(err))
	}
	return sha256.Sum256(data), nil
}

// Write puts data at path, replacing what is there; the folder is made if it is missing (readable by its user only).
func Write(path string, data []byte) error { return write(path, data, nil, nil) }

// WriteUnchanged is Write that first checks, just before the rename, that the file still holds what since says;
// otherwise it writes nothing and returns ErrChanged.
func WriteUnchanged(path string, data []byte, since Snapshot) error {
	return write(path, data, &since, nil)
}

func write(path string, data []byte, since *Snapshot, atStage func(stage string)) error {
	name, err := stage(path, data, atStage)
	if err != nil {
		return err
	}
	defer os.Remove(name) // gone already when it was renamed into place
	if since != nil {
		now, err := Take(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(now[:], since[:]) {
			return ErrChanged
		}
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, errors.Unwrap(err))
	}
	return nil
}

// stage writes data to a new file beside path, with the final rights before any content, and gives its name.
func stage(path string, data []byte, atStage func(stage string)) (name string, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("make the folder of %s: %w", path, errors.Unwrap(err))
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".")
	if err != nil {
		return "", fmt.Errorf("stage %s: %w", path, errors.Unwrap(err))
	}
	name = f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(name)
		}
	}()
	// The rights come before the content: the staged file is never readable by another user.
	if err := os.Chmod(name, 0o600); err != nil {
		return "", fmt.Errorf("stage %s: %w", path, errors.Unwrap(err))
	}
	if err := restrict(name); err != nil {
		return "", fmt.Errorf("stage %s: %w", path, err)
	}
	if _, err := f.Write(data); err != nil {
		return "", fmt.Errorf("write %s: %w", path, errors.Unwrap(err))
	}
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("write %s: %w", path, errors.Unwrap(err))
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("write %s: %w", path, errors.Unwrap(err))
	}
	if atStage != nil {
		atStage(name)
	}
	return name, nil
}
