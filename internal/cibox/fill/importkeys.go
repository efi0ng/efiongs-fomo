package fill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// keySource is a file that is to be the repository's key of a name.
type keySource struct {
	name, path string
	by         string // what names it: a setting, the box file, --key, the keys folder
	elsewhere  bool   // a setting names it outside the keys folder
}

func (im *importing) name(s keySource) {
	key := strings.ToLower(s.name) // two spellings are one file on Windows and a Mac
	im.named[key] = append(im.named[key], s)
}

// files plans the key files the settings name, the deploy keys, the rights list's keys and the word list.
func (im *importing) files() error {
	for name, places := range im.deployKeys() {
		for _, place := range places {
			if _, err := os.Stat(place); err == nil {
				im.name(keySource{name: name, path: place, by: "the box file's deploy key"})
			}
		}
	}
	if err := im.keysFolder(); err != nil {
		return err
	}
	var names []string
	for name := range im.named {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := im.key(im.named[name]); err != nil {
			return err
		}
	}
	info, err := os.Stat(im.denied)
	if err != nil {
		return nil
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a folder, and a file of words is expected: nothing was written", im.denied)
	}
	data, err := os.ReadFile(im.denied)
	if err != nil {
		return fmt.Errorf("%s cannot be read: nothing was written", im.denied)
	}
	_, err = im.file(opsrepo.Words, denylistName, data)
	return err
}

// keysFolder adds the keys folder's files that the rights list names, and those another source has the name of, so
// that the two are compared; it notes the rest.
func (im *importing) keysFolder() error {
	listed := slices.Clone(im.rights.SharedKeys)
	for _, id := range im.rights.Names()[1:] {
		listed = append(listed, im.rights.Identity[id].Keys...)
	}
	here, err := os.ReadDir(im.keys)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range here {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		if len(im.named[strings.ToLower(name)]) == 0 && !slices.Contains(listed, name) {
			im.unnamed = append(im.unnamed, "keys/"+name)
			continue
		}
		im.name(keySource{name: name, path: filepath.Join(im.keys, name), by: "the keys folder"})
	}
	return nil
}

// key plans one key of the repository from the files that are to be it, which must all hold the same.
func (im *importing) key(sources []keySource) error {
	first := sources[0]
	var data []byte
	for i, s := range sources {
		one, err := os.ReadFile(s.path)
		if err != nil {
			return fmt.Errorf("%s (named by %s) cannot be read: nothing was written", s.path, s.by)
		}
		if i == 0 {
			data = one
		} else if s.name != first.name || cibox.LF(string(one)) != cibox.LF(string(data)) {
			return fmt.Errorf("two different key files are called %s: the one of %s and the one of %s; give one another file name; nothing was written", first.name, first.by, s.by)
		}
	}
	if !im.access.GetsKey(first.name) {
		return nil
	}
	label := "keys/" + first.name
	held, err := im.file(opsrepo.Keys+"/"+first.name, label, data)
	if err != nil {
		return err
	}
	if by := im.refs[strings.ToLower(first.name)]; by != "" && !held {
		return fmt.Errorf("the repository holds another key called %s than the one %s names: `import --replace %s` or give yours another file name; nothing was written", first.name, by, label)
	}
	// A setting that names a file elsewhere stays as it is here; the keys folder gets the copy every computer has.
	if i := slices.IndexFunc(sources, func(s keySource) bool { return s.elsewhere }); held && i >= 0 {
		copy := filepath.Join(im.keys, first.name)
		if _, err := os.Stat(copy); errors.Is(err, fs.ErrNotExist) {
			im.copies = append(im.copies, privatefile.File{Path: copy, Data: data})
			im.copied = append(im.copied, label+" (from the file "+sources[i].by+" names)")
		}
	}
	return nil
}

// file plans a whole file of the repository; held says whether the repository then holds data.
func (im *importing) file(repo, label string, data []byte) (held bool, err error) {
	sealed, differs, err := im.whole(repo, data)
	if err != nil || sealed == nil {
		return err == nil, err
	}
	if !differs {
		im.added = append(im.added, label)
	} else if !im.takes("", label) {
		return false, nil
	}
	im.out = append(im.out, privatefile.File{Path: im.repo(repo), Data: sealed})
	return true, nil
}
