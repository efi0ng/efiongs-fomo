package opsrepo

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

// Form is how the file at the slash path from the root is encrypted.
func Form(file string) sops.Form {
	if path.Dir(file) == Identities {
		return sops.Env
	}
	return sops.Whole
}

// Check names every file below secrets/ that is not wholly encrypted, each with why: the files as they are in the folder
// and, in a git checkout, as the index has them, which is what a commit takes. It shows none of their text.
func Check(root string) (found []string, err error) {
	say := func(file string, err error) {
		if line := file + ": " + err.Error(); !slices.Contains(found, line) {
			found = append(found, line)
		}
	}
	err = filepath.WalkDir(filepath.Join(root, Secrets), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !d.Type().IsRegular() {
			say(rel, errors.New("it is no ordinary file"))
			return nil
		}
		text, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := sops.Check(text, Form(rel)); err != nil {
			say(rel, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	git := func(args ...string) ([]byte, error) {
		cmd := starter.New("git", args...)
		cmd.Dir = root
		return cmd.Output()
	}
	list, err := git("ls-files", "-z", "--", Secrets)
	if err != nil {
		return found, nil // not a checkout: the folder is all there is
	}
	for _, file := range strings.Split(strings.TrimRight(string(list), "\x00"), "\x00") {
		if file == "" {
			continue
		}
		text, err := git("show", ":./"+file)
		if err != nil {
			return nil, errors.New("git could not read what a commit would take of " + file)
		}
		if err := sops.Check(text, Form(file)); err != nil {
			say(file, err)
		}
	}
	return found, nil
}
