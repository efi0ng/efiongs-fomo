package fill

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// ImportOptions are what an import is told.
type ImportOptions struct {
	Replace []string // what the repository holds otherwise and this computer's value replaces
	Plain   []string // names new to the readable settings/ that hold no secret
	Keys    []string // further files of the keys folder to take
}

// Import writes into the repository what this computer holds and it does not. A value that differs is replaced only
// when o.Replace names it, and a name new to the readable settings/ is written only when o.Plain does.
func Import(ctx context.Context, d Deps, o ImportOptions) error {
	if err := d.SayIdentity(); err != nil {
		return err
	}
	w, err := change(ctx, d)
	if err != nil {
		return err
	}
	im := &importing{writing: w, replace: newChoices("--replace", o.Replace), plain: newChoices("--plain", o.Plain),
		named: map[string][]keySource{}, refs: map[string]string{}}
	for _, name := range o.Keys {
		name = filepath.Base(name)
		im.name(keySource{name: name, path: filepath.Join(w.keys, name), by: "--key"})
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
	for _, c := range []*choices{im.replace, im.plain} {
		if err := c.check(); err != nil {
			return err
		}
	}
	if err := privatefile.WriteAll(append(slices.Clone(im.out), im.copies...)); err != nil {
		return err
	}
	return im.report()
}

type importing struct {
	*writing
	replace, plain *choices
	named          map[string][]keySource // the key files something names, by folded name
	refs           map[string]string      // the keys a setting newly written names: by which setting
	out            []privatefile.File     // of the repository
	copies         []privatefile.File     // of the keys folder

	added, replaced, differs, heldBack, absolute, unnamed, copied []string
}

// takes says whether the repository is to hold this computer's value of the labelled thing, which it holds another of.
func (im *importing) takes(bare string, labels ...string) bool {
	if im.replace.named(bare, labels...) {
		im.replaced = append(im.replaced, labels[0])
		return true
	}
	im.differs = append(im.differs, labels[0])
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
		value := im.portable(f.Local+" "+name, name, here.values[key])
		line, err := render(name, value)
		if err != nil {
			return err
		}
		label, local := f.Repo+" "+name, f.Local+" "+name
		switch {
		case held.values[key] == value:
			continue
		case !f.Sealed && absolutePath(value):
			im.absolute = append(im.absolute, local)
			continue
		case held.values[key] != "":
			if !im.takes(name, label, local) {
				continue
			}
		case !f.Sealed && !im.plain.named(name, label, local):
			im.heldBack = append(im.heldBack, label)
			continue
		default:
			im.added = append(im.added, label)
		}
		if rest, ok := strings.CutPrefix(value, keysMark); ok {
			im.refs[strings.ToLower(rest)] = local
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

var absoluteStart = regexp.MustCompile(`^(/|\\|[A-Za-z]:[\\/])`)

// absolutePath says whether the value, or one of a list in it, is a path of one computer, in either system's form.
func absolutePath(value string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(value, func(r rune) bool { return r == ';' || r == ',' }), func(part string) bool {
		return absoluteStart.MatchString(strings.TrimSpace(part))
	})
}

// portable is a value as every computer can use it: a path in the keys folder, or a key file named elsewhere, as the
// keys folder's mark and the file's name; that file is then one to take. by says which setting names it.
func (im *importing) portable(by, name, value string) string {
	expanded := secretfile.Paths(value, im.Where.Environ, im.Where.Home)
	if len(expanded) != 1 || !filepath.IsAbs(expanded[0]) {
		return value
	}
	file := filepath.Clean(expanded[0])
	info, err := os.Stat(file)
	there := err == nil && info.Mode().IsRegular()
	if rel, err := filepath.Rel(im.keys, file); err == nil && rel == filepath.Base(file) {
		if there {
			im.name(keySource{name: rel, path: file, by: by})
		}
		return keysMark + rel
	}
	if there && strings.HasSuffix(strings.ToUpper(name), "_KEY_FILE") {
		base := filepath.Base(file)
		im.name(keySource{name: base, path: file, by: by, elsewhere: true})
		return keysMark + base
	}
	return value
}

// unlisted are the computer's identity files that are of no identity the rights list names: they are read by nothing
// here.
func (s *session) unlisted() ([]string, error) {
	entries, err := os.ReadDir(s.secrets)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	known := s.rights.EnvFiles()
	var names []string
	for _, e := range entries {
		if identityFile.MatchString(e.Name()) && !slices.ContainsFunc(known, func(f opsrepo.EnvFile) bool { return strings.EqualFold(f.Local, e.Name()) }) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

var identityFile = regexp.MustCompile(`^(settings|secrets)\..+\.env$`)

func (im *importing) report() error {
	unlisted, err := im.unlisted()
	if err != nil {
		return err
	}
	list := func(head string, names []string) {
		if len(names) > 0 {
			im.say("%s: %s", head, strings.Join(names, ", "))
		}
	}
	list("added to the repository", im.added)
	list("replaced in the repository", im.replaced)
	list("differs, and is left as the repository has it (`import --replace NAME` or `set-up --take NAME`)", im.differs)
	list("held back, as settings/ is readable on GitHub: only a value that is no secret may go there, and a secret moves to the secrets file first. Then `import --plain NAME`", im.heldBack)
	list("left out, as an absolute path is one computer's own (write it from ~/)", im.absolute)
	list("not taken, as no setting names it (`import --key NAME`)", im.unnamed)
	list("not read, as "+opsrepo.RightsFile+" names no such identity", unlisted)
	list("copied into the keys folder, where every computer has it; your settings and your own files are as they were", im.copied)
	if len(im.out) == 0 {
		im.say("nothing new to import")
		return nil
	}
	im.say("%d files of %s changed; commit them and push", len(im.out), im.root)
	return nil
}
