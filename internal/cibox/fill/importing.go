package fill

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Import writes into the repository what this computer holds and it does not. A value that differs is replaced only for
// a name in replace; keys are further files of the keys folder to take.
func Import(ctx context.Context, d Deps, replace, keys []string) error {
	w, err := change(ctx, d)
	if err != nil {
		return err
	}
	im := &importing{writing: w, replace: replace, take: map[string]string{}}
	for _, name := range keys {
		im.take[filepath.Base(name)] = filepath.Join(w.keys, filepath.Base(name))
	}
	for _, f := range w.rights.EnvFiles() {
		if w.access.Gets(f.Identity) {
			if err := im.env(f); err != nil {
				return err
			}
		}
	}
	if err := im.files(); err != nil {
		return err
	}
	if err := privatefile.WriteAll(im.out); err != nil {
		return err
	}
	list := func(head string, names []string) {
		if len(names) > 0 {
			d.say("%s: %s", head, strings.Join(names, ", "))
		}
	}
	list("added to the repository", im.added)
	list("replaced in the repository", im.replaced)
	list("differs, and is left as the repository has it (`import --replace NAME` or `set-up --take NAME`)", im.differs)
	list("not taken, as no setting names it (`import --key NAME`)", im.unnamed)
	if len(im.out) == 0 {
		d.say("nothing new to import")
		return nil
	}
	d.say("%d files of %s changed; commit them and push", len(im.out), w.root)
	return nil
}

type importing struct {
	*writing
	replace                           []string
	take                              map[string]string // the key files to take: where each is, by name
	out                               []privatefile.File
	added, replaced, differs, unnamed []string
}

// takes says whether the repository is to hold this computer's value of the labelled thing, which it holds another of.
func (im *importing) takes(label string, names ...string) bool {
	if slices.ContainsFunc(append(names, "all"), func(n string) bool { return slices.Contains(im.replace, n) }) {
		im.replaced = append(im.replaced, label)
		return true
	}
	im.differs = append(im.differs, label)
	return false
}

// env plans one dotenv file of the repository from the computer's of the same kind.
func (im *importing) env(f opsrepo.EnvFile) error {
	goos := im.Where.GOOS
	file := filepath.Join(im.secrets, f.Local)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	here, err := parseDotenv(goos, string(data), file)
	if err != nil {
		return err
	}
	held, err := im.held(f.Repo, f.Sealed)
	if err != nil {
		return err
	}
	var pairs []pair
	for _, name := range here.names {
		key := machinedir.Fold(goos, name)
		value := im.portable(name, here.values[key])
		line, err := render(name, value)
		if err != nil {
			return err
		}
		switch held.values[key] {
		case value:
			continue
		case "":
			im.added = append(im.added, f.Repo+" "+name)
		default:
			if !im.takes(f.Repo+" "+name, name) {
				continue
			}
		}
		pairs = append(pairs, pair{name, line})
	}
	if len(pairs) == 0 {
		return nil
	}
	text, err := im.writing.env(f.Repo, f.Sealed, pairs)
	if err != nil {
		return err
	}
	im.out = append(im.out, privatefile.File{Path: im.repo(f.Repo), Data: text})
	return nil
}

// portable is a value as every computer can use it: a path in the keys folder, or a key file named elsewhere, as the
// keys folder's mark and the file's name; that file is then one to take.
func (im *importing) portable(name, value string) string {
	expanded := secretfile.Paths(value, im.Where.Environ, im.Where.Home)
	if len(expanded) != 1 || !filepath.IsAbs(expanded[0]) {
		return value
	}
	file := filepath.Clean(expanded[0])
	info, err := os.Stat(file)
	there := err == nil && info.Mode().IsRegular()
	if rel, err := filepath.Rel(im.keys, file); err == nil && rel == filepath.Base(file) {
		if there {
			im.take[rel] = file
		}
		return keysMark + rel
	}
	if there && strings.HasSuffix(strings.ToUpper(name), "_KEY_FILE") {
		im.take[filepath.Base(file)] = file
		return keysMark + filepath.Base(file)
	}
	return value
}

// files plans the key files the settings name, the deploy keys, the rights list's keys and the word list.
func (im *importing) files() error {
	for name, places := range im.deployKeys() {
		if _, err := os.Stat(places[0]); err == nil {
			im.take[name] = places[0]
		}
	}
	listedKeys := slices.Clone(im.rights.SharedKeys)
	for _, id := range im.rights.Names()[1:] {
		listedKeys = append(listedKeys, im.rights.Identity[id].Keys...)
	}
	here, err := os.ReadDir(im.keys)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range here {
		name := e.Name()
		if _, taken := im.take[name]; taken || !e.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		if slices.Contains(listedKeys, name) {
			im.take[name] = filepath.Join(im.keys, name)
		} else {
			im.unnamed = append(im.unnamed, "keys/"+name)
		}
	}
	var names []string
	for name := range im.take {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !im.access.GetsKey(name) {
			continue
		}
		if err := im.file(opsrepo.Keys+"/"+name, "keys/"+name, im.take[name]); err != nil {
			return err
		}
	}
	if _, err := os.Stat(im.denied); err != nil {
		return nil
	}
	return im.file(opsrepo.Words, denylistName, im.denied)
}

func (im *importing) file(repo, label, from string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return fmt.Errorf("%s cannot be read: nothing was written", from)
	}
	sealed, differs, err := im.whole(repo, data)
	if err != nil || sealed == nil {
		return err
	}
	if !differs {
		im.added = append(im.added, label)
	} else if !im.takes(label, label) {
		return nil
	}
	im.out = append(im.out, privatefile.File{Path: im.repo(repo), Data: sealed})
	return nil
}
