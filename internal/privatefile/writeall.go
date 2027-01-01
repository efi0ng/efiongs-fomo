package privatefile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// File is one file WriteAll puts in place.
type File struct {
	Path string
	Data []byte
}

// rename puts a staged file in place; a test makes one fail part way.
var rename = os.Rename

// WriteAll writes the files together: every new content is staged beside its place before any old file is replaced, and
// when one cannot be replaced, those already replaced get their old content back. A file is never half written.
func WriteAll(files []File) error {
	staged := make([]string, 0, len(files))
	defer func() {
		for _, name := range staged {
			os.Remove(name) // gone already when it was renamed into place
		}
	}()
	old := make([][]byte, len(files))
	there := make([]bool, len(files))
	for i, f := range files {
		data, err := os.ReadFile(f.Path)
		switch {
		case err == nil:
			old[i], there[i] = data, true
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("read %s: %w", f.Path, errors.Unwrap(err))
		}
		name, err := stage(f.Path, f.Data, nil)
		if err != nil {
			return err
		}
		staged = append(staged, name)
	}
	for i, f := range files {
		if err := rename(staged[i], f.Path); err != nil {
			err = fmt.Errorf("replace %s: %w", f.Path, errors.Unwrap(err))
			for j := i - 1; j >= 0; j-- {
				var back error
				if there[j] {
					back = Write(files[j].Path, old[j])
				} else {
					back = os.Remove(files[j].Path)
				}
				if back != nil {
					err = fmt.Errorf("%w; %s could not be put back", err, files[j].Path)
				}
			}
			return err
		}
	}
	return nil
}
