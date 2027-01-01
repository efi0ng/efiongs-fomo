package fill

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// keysMark begins a value of the repository that is a file of the computer's keys folder.
const keysMark = "{keys}/"

// denylistName is the word list's name in what a command says and takes.
const denylistName = "denylist"

// Options are what a set-up is told.
type Options struct {
	Name      string            // this computer's name in the list
	Checkouts map[string]string // a project's copy here, by the project's name
	Take      []string          // the names whose repository value replaces this computer's; "all" is every one
}

// plan is what a fill would write and what it says about it.
type plan struct {
	take                   []string
	files                  []privatefile.File
	missing, differs, only []string
	taken, noCopy          []string
}

// put plans data at path unless the file holds it already.
func (p *plan) put(path string, data []byte) {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return
	}
	p.files = append(p.files, privatefile.File{Path: path, Data: data})
}

// takes says whether a difference in the named thing is settled for the repository, and notes which way it went.
func (p *plan) takes(label string, names ...string) bool {
	if slices.ContainsFunc(append(names, "all"), func(n string) bool { return slices.Contains(p.take, n) }) {
		p.taken = append(p.taken, label)
		return true
	}
	p.differs = append(p.differs, label)
	return false
}

// SetUp fills this computer from the repository: its settings and secrets, its keys, the Monitor's file, the pointer to
// the box file and its own copy of needs-you. Everything is opened and checked before the first write.
func SetUp(ctx context.Context, d Deps, o Options) error {
	s, err := open(d, opsrepo.Refresh)
	if err != nil {
		return err
	}
	p := &plan{take: o.Take}
	waiting := false
	if s.found {
		public, err := d.AgeKey()
		if err != nil {
			return err
		}
		if err := s.current(ctx); err != nil {
			return err
		}
		if waiting, err = s.waiting(public, o.Name); err != nil {
			return err
		}
	}
	if s.found && !waiting {
		if err := s.planSecrets(p); err != nil {
			return err
		}
		if err := s.planMonitor(p, o.Checkouts); err != nil {
			return err
		}
	}
	if err := s.planPointer(p); err != nil {
		return err
	}
	copy, err := s.needsYou()
	if err != nil {
		return err
	}
	var program []byte
	if copy.old {
		if program, err = s.pinnedNeedsYou(); err != nil {
			return err
		}
	}
	if err := privatefile.WriteAll(p.files); err != nil {
		return err
	}
	switch {
	case !s.found:
		d.say("%s has no %s: it holds no settings or secrets to fill from", s.root, opsrepo.RightsFile)
	case waiting:
		d.say("this computer cannot open the secrets yet: add it on a computer that can (the line above), commit and push there, pull %s here, then run set-up again", s.root)
	default:
		s.report(p, "added")
	}
	if program != nil {
		if err := replaceProgram(copy.path, program); err != nil {
			return errors.New("the files were filled, but " + copy.path + " could not be replaced with the pinned needs-you")
		}
		d.say("replaced %s with the pinned needs-you", copy.path)
	}
	return nil
}

// waiting says whether the list does not yet hold this computer's key while there are secrets to open. A list that has
// another key under this computer's name is a wrong key, and refused.
func (s *session) waiting(public, name string) (bool, error) {
	list, err := s.computersList()
	if err != nil {
		return false, err
	}
	if listed(list, public) {
		return false, nil
	}
	for _, c := range list {
		if c.Name == name && c.Age != "" {
			return false, errors.New("the list holds another age key for " + name + " than the one here: add this computer again; nothing was written")
		}
	}
	files, err := s.sealedFiles()
	return len(files) > 0, err
}

// planSecrets opens every file this identity gets and plans the computer's.
func (s *session) planSecrets(p *plan) error {
	for _, f := range s.rights.EnvFiles() {
		if !s.access.Gets(f.Identity) {
			continue
		}
		var text []byte
		_, err := os.Stat(s.repo(f.Repo))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case f.Sealed:
			if text, err = s.decrypt(f.Repo); err != nil {
				return err
			}
		default:
			if text, err = os.ReadFile(s.repo(f.Repo)); err != nil {
				return err
			}
		}
		if err := s.planEnv(p, f, string(text)); err != nil {
			return err
		}
	}
	return s.planFiles(p)
}

// planEnv adds to the computer's file the names it lacks, and takes a differing value only when told to.
func (s *session) planEnv(p *plan, f opsrepo.EnvFile, text string) error {
	goos := s.Where.GOOS
	from, err := parseDotenv(goos, text, f.Repo)
	if err != nil {
		return err
	}
	path := filepath.Join(s.secrets, f.Local)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	here, err := parseDotenv(goos, string(data), path)
	if err != nil {
		return err
	}
	out := here.text
	for _, name := range from.names {
		key := machinedir.Fold(goos, name)
		line, want := from.lines[key], from.values[key]
		local := here.values[key]
		if rest, ok := strings.CutPrefix(want, keysMark); ok {
			want = filepath.Join(s.keys, filepath.FromSlash(rest))
			if line, err = render(name, want); err != nil {
				return err
			}
			if local != "" {
				local = filepath.Clean(local)
			}
		}
		switch {
		case local == want:
			continue
		case local == "":
			p.missing = append(p.missing, f.Local+" "+name)
		case !p.takes(f.Local+" "+name, name):
			continue
		}
		out = withLine(goos, out, name, line)
	}
	for _, name := range here.names {
		if from.values[machinedir.Fold(goos, name)] == "" {
			p.only = append(p.only, f.Local+" "+name)
		}
	}
	if out != here.text {
		p.put(path, []byte(out))
	}
	return nil
}

// planFiles plans the key files this identity gets and the word list.
func (s *session) planFiles(p *plan) error {
	names, err := opsrepo.KeyNames(s.root)
	if err != nil {
		return err
	}
	deploy := s.deployKeys()
	for _, name := range names {
		if !s.access.GetsKey(name) {
			continue
		}
		data, err := s.decrypt(opsrepo.Keys + "/" + name)
		if err != nil {
			return err
		}
		targets := deploy[name]
		if len(targets) == 0 {
			targets = []string{filepath.Join(s.keys, name)}
		}
		for _, target := range targets {
			if err := s.planFile(p, "keys/"+name, target, data); err != nil {
				return err
			}
		}
	}
	here, err := os.ReadDir(s.keys)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range here {
		if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") && !slices.Contains(names, e.Name()) {
			p.only = append(p.only, "keys/"+e.Name())
		}
	}
	if _, err := os.Stat(s.repo(opsrepo.Words)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	words, err := s.decrypt(opsrepo.Words)
	if err != nil {
		return err
	}
	return s.planFile(p, denylistName, s.denied, words)
}

// planFile plans a whole file: a differing one is replaced only when told to. Line endings are no difference.
func (s *session) planFile(p *plan, label, path string, data []byte) error {
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.missing = append(p.missing, label)
	case err != nil:
		return err
	case cibox.LF(string(old)) == cibox.LF(string(data)):
		return nil
	case !p.takes(label, label):
		return nil
	}
	p.put(path, data)
	return nil
}

// deployKeys are the places below the home folder that the box file reads deploy keys from, by file name.
func (s *session) deployKeys() map[string][]string {
	places := map[string][]string{}
	for _, k := range s.Box.RepoKeys() {
		file := filepath.Join(s.Where.Home, filepath.FromSlash(k.File))
		name := filepath.Base(file)
		if !slices.Contains(places[name], file) {
			places[name] = append(places[name], file)
		}
	}
	return places
}

// report says what was filled, or would be, and what was left alone, by name.
func (s *session) report(p *plan, filled string) {
	if s.access.Identity != "" {
		s.say("as %s: the shared files and its own", s.access.Identity)
	}
	list := func(head string, names []string) {
		if len(names) > 0 {
			s.say("%s: %s", head, strings.Join(names, ", "))
		}
	}
	list(filled, p.missing)
	list("taken from the repository", p.taken)
	list("differs, and is kept (`set-up --take NAME` takes the repository's, `import --replace NAME` puts this computer's there)", p.differs)
	list("only on this computer, and kept", p.only)
	list("no copy here, so left out of the Monitor's file (`set-up --checkout NAME=PATH`)", p.noCopy)
	if len(p.missing) == 0 && len(p.differs) == 0 {
		s.say("nothing is missing and nothing differs")
	}
}

// Status says what set-up would fill and what differs, and writes nothing.
func Status(ctx context.Context, d Deps) error {
	s, err := open(d, opsrepo.Refresh)
	if err != nil {
		return err
	}
	if up, err := d.Upstream(ctx); err != nil {
		d.say("cannot tell whether %s is current: %v", s.root, err)
	} else if up.Behind > 0 {
		d.say("%s is %d commits behind GitHub: pull there", s.root, up.Behind)
	}
	copy, err := s.needsYou()
	if err != nil {
		return err
	}
	if copy.old {
		d.say("%s is not the pinned needs-you: set-up replaces it", copy.path)
	}
	if !s.found {
		d.say("%s has no %s: it holds no settings or secrets", s.root, opsrepo.RightsFile)
		return nil
	}
	list, err := d.computersList()
	if err != nil {
		return err
	}
	files, err := d.sealedFiles()
	if err != nil {
		return err
	}
	if len(files) > 0 {
		if _, err := os.Stat(d.keyFile()); err != nil {
			d.say("this computer has no key yet: run `ci-box computer set-up`")
			return nil
		}
		public, err := d.AgeKey()
		if err != nil {
			return err
		}
		if !listed(list, public) {
			d.say("this computer cannot open the secrets: its key is not in the list of this checkout")
			return nil
		}
	}
	p := &plan{}
	if err := s.planSecrets(p); err != nil {
		return err
	}
	if err := s.planMonitor(p, nil); err != nil {
		return err
	}
	if err := s.planPointer(p); err != nil {
		return err
	}
	s.report(p, "missing")
	return nil
}
