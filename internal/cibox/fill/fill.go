// Package fill keeps a computer's settings and secrets as the ops repository has them: the repository that holds the
// box file (package opsrepo). It fills the files the tools read, says what differs, and writes a computer's values back
// into the repository. It shows names, never a value.
package fill

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

// AgeKeyFile is the computer's private age key, beside its other keys.
const AgeKeyFile = "age.key"

// Deps is what the commands use outside their own decisions.
type Deps struct {
	Box     *cibox.Box
	BoxFile string // the box file's absolute path; the repository is its folder
	Where   cibox.Where
	Dir     string // the current folder, whose .env may name who is asking
	Out     io.Writer
	// Upstream says how far the repository's checkout is behind GitHub's default branch.
	Upstream func(context.Context) (files.Upstream, error)
	// Fetch downloads a pinned program that is not in the cache.
	Fetch func(url string) ([]byte, error)
}

func (d Deps) say(format string, a ...any) { fmt.Fprintf(d.Out, format+"\n", a...) }

// session is one command's view of the repository and the computer.
type session struct {
	Deps
	root    string
	system  machinedir.System
	secrets string // the computer's secrets folder
	keys    string
	denied  string // the computer's word list
	rights  opsrepo.Rights
	found   bool // the repository has a rights list, so settings and secrets
	access  opsrepo.Access
	program *sops.Program
}

// Identity is who is asking: FOMO_IDENTITY from the environment, else from the current folder's .env, else from the
// repository's; from says which. None is the owner.
func (d Deps) Identity() (name, from string, err error) {
	if v := machinedir.Lookup(d.Where.GOOS, d.Where.Environ)(secretfile.IdentityKey); v != "" {
		return v, "the environment", secretfile.CheckIdentity(v)
	}
	for _, dir := range []string{d.Dir, d.Box.Root} {
		if dir == "" {
			continue
		}
		file := filepath.Join(dir, ".env")
		values, err := secretfile.Load([]string{file})
		if err != nil {
			return "", "", err
		}
		for k, v := range values {
			if machinedir.Fold(d.Where.GOOS, k) == secretfile.IdentityKey && v != "" {
				return v, file, secretfile.CheckIdentity(v)
			}
		}
	}
	return "", "", nil
}

// open reads the rights list and who is asking, and refuses an identity that may not do the action.
func open(d Deps, action string) (*session, error) {
	s := &session{Deps: d, root: d.Box.Root, system: d.Where.System()}
	var err error
	if s.secrets, err = s.system.Secrets(); err != nil {
		return nil, err
	}
	base, err := s.system.Base()
	if err != nil {
		return nil, err
	}
	s.denied = filepath.Join(base, "denylist")
	if s.keys, err = s.system.Keys(); err != nil {
		return nil, err
	}
	if s.rights, s.found, err = opsrepo.ReadRights(s.root); err != nil {
		return nil, err
	}
	name, from, err := d.Identity()
	if err != nil {
		return nil, err
	}
	s.access = opsrepo.Access{Identity: name, Rights: s.rights}
	if name == "" || !s.found {
		return s, nil
	}
	if _, ok := s.rights.Identity[name]; !ok {
		return nil, fmt.Errorf("%s does not name the identity %s (from %s): nothing was written", opsrepo.RightsFile, name, from)
	}
	if !s.access.May(action) {
		return nil, fmt.Errorf("the identity %s (from %s) may not %s, by %s: nothing was written", name, from, action, opsrepo.RightsFile)
	}
	return s, nil
}

// current refuses a checkout that is behind GitHub, or that cannot be compared with it: an old value would be written.
func (s *session) current(ctx context.Context) error {
	up, err := s.Upstream(ctx)
	if err != nil {
		return fmt.Errorf("cannot tell whether %s is current (%v): nothing was written", s.root, err)
	}
	if up.Behind > 0 {
		return fmt.Errorf("%s is %d commits behind GitHub: pull there first; nothing was written", s.root, up.Behind)
	}
	return nil
}

// AgeKey makes this computer's age key once, and gives its public half.
func (d Deps) AgeKey() (string, error) {
	file := d.keyFile()
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		var made *age.HybridIdentity
		if made, err = age.GenerateHybridIdentity(); err == nil {
			data = []byte(made.String() + "\n")
			err = privatefile.Write(file, data)
		}
	}
	if err != nil {
		return "", err
	}
	key, err := age.ParseHybridIdentity(strings.TrimSpace(string(data)))
	if err != nil {
		return "", fmt.Errorf("%s does not hold an age key", file)
	}
	return key.Recipient().String(), nil
}

func (d Deps) keyFile() string { return filepath.Join(d.Box.Credentials(d.Where), AgeKeyFile) }

// sops is the pinned program with this computer's key.
func (s *session) sops() (sops.Program, error) {
	if s.program == nil {
		path, err := sops.Install(s.system, runtime.GOARCH, s.Fetch)
		if err != nil {
			return sops.Program{}, err
		}
		s.program = &sops.Program{Path: path, KeyFile: s.keyFile(), Environ: s.Where.Environ}
	}
	return *s.program, nil
}

// repo is the file at the slash path in the repository.
func (s *session) repo(file string) string { return filepath.Join(s.root, filepath.FromSlash(file)) }

// decrypt is the content of the repository's encrypted file.
func (s *session) decrypt(file string) ([]byte, error) {
	program, err := s.sops()
	if err != nil {
		return nil, err
	}
	out, err := program.Decrypt(s.repo(file), opsrepo.Form(file))
	if err != nil {
		return nil, fmt.Errorf("%s cannot be opened with this computer's key: nothing was written", file)
	}
	return out, nil
}

// sealedFiles are the files below secrets/, as slash paths from the root.
func (d Deps) sealedFiles() ([]string, error) {
	var all []string
	err := filepath.WalkDir(filepath.Join(d.Box.Root, opsrepo.Secrets), func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			return err
		}
		rel, err := filepath.Rel(d.Box.Root, p)
		all = append(all, filepath.ToSlash(rel))
		return err
	})
	return all, err
}

// computersList is the list beside the box file.
func (d Deps) computersList() (computers.List, error) {
	list, _, err := computers.Read(filepath.Join(d.Box.Root, computers.FileName))
	return list, err
}

// recipients are who every encrypted file is for: the computers of the list that have an age key, and the recovery key.
func (s *session) recipients(list computers.List) []string {
	var all []string
	for _, c := range list {
		if c.Age != "" {
			all = append(all, c.Age)
		}
	}
	return append(all, s.rights.Recovery)
}

// listed says whether the list holds the public age key.
func listed(list computers.List, public string) bool {
	return slices.ContainsFunc(list, func(c computers.Computer) bool { return c.Age == public })
}
