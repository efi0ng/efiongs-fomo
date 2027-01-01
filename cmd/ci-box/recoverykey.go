package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// recoveryKey makes the one key that opens everything and is on no computer: its private half goes to a new file, for the
// owner's password manager, and only its public half is shown.
func recoveryKey(file string, out io.Writer) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("there is a file there already: name a new one")
	}
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return errors.New("that is inside a git checkout: name a file outside every one")
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	if err := privatefile.Write(abs, []byte(key.String()+"\n")); err != nil {
		return err
	}
	fmt.Fprintf(out, "the recovery key is in %s: put its content in your password manager, then delete the file\n", abs)
	fmt.Fprintf(out, "for rights.toml: recovery = %q\n", key.Recipient().String())
	return nil
}
