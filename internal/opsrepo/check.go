package opsrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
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
// and, in a git checkout, as the index has them, which is what a commit takes. It shows none of their text. checked is
// how many files it read; a folder that is not the repository's is an error, not a clean one.
func Check(root string) (found []string, checked int, err error) {
	files := map[string]bool{}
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
		files[rel] = true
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
		return nil, 0, err
	}
	git := func(args ...string) ([]byte, error) {
		cmd := starter.New("git", args...)
		cmd.Dir = root
		return cmd.Output()
	}
	list, err := git("ls-files", "-z", "--", Secrets)
	if err != nil {
		list = nil // not a checkout: the folder is all there is
	}
	for _, file := range strings.Split(strings.TrimRight(string(list), "\x00"), "\x00") {
		if file == "" {
			continue
		}
		text, err := git("show", ":./"+file)
		if err != nil {
			return nil, 0, errors.New("git could not read what a commit would take of " + file)
		}
		files[file] = true
		if err := sops.Check(text, Form(file)); err != nil {
			say(file, err)
		}
	}
	if len(files) == 0 && !isRepository(root) {
		return nil, 0, fmt.Errorf("%s is not the ops repository's folder: it has no %s, no %s and no %s/", root, computers.FileName, RightsFile, Secrets)
	}
	return found, len(files), nil
}

func isRepository(root string) bool {
	return slices.ContainsFunc([]string{computers.FileName, RightsFile, Secrets}, func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	})
}
