// Package opsrepo is the layout of the private repository that holds a box file, and with it the Factory's settings and
// secrets: what is not secret in settings/, everything in secrets/ encrypted with sops, each identity's rights in
// rights.toml and the Monitor's project list in settings/monitor.toml. It names no project and no computer.
package opsrepo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// The places in the repository, as slash paths from its root.
const (
	RightsFile  = "rights.toml"
	Settings    = "settings"
	Secrets     = "secrets"
	Identities  = "secrets/identities"
	Keys        = "secrets/keys"
	Words       = "secrets/private-words.txt"
	MonitorFile = "settings/monitor.toml"
	// Shared is the file every identity reads, in place of an identity's name.
	Shared = "shared"
)

// The things an identity may do. Giving a new computer access is no identity's: it is done with none.
const (
	Refresh = "refresh"
	Set     = "set"
	Remove  = "remove"
)

// Rights is rights.toml.
type Rights struct {
	// Recovery is the public half of the one key, on no computer, that opens everything.
	Recovery   string              `toml:"recovery"`
	SharedKeys []string            `toml:"shared_keys" optional:"true"`
	Identity   map[string]Identity `toml:"identity" optional:"true"`
}

// Identity is one identity's rights: what it may do, and the files of secrets/keys it gets beside the shared ones.
type Identity struct {
	May  []string `toml:"may"`
	Keys []string `toml:"keys" optional:"true"`
}

var identityName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// ReadRights is the rights list of the repository at root; found is false when there is none, which is a repository that
// holds no settings or secrets yet.
func ReadRights(root string) (r Rights, found bool, err error) {
	file := filepath.Join(root, RightsFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Rights{}, false, nil
	}
	if err != nil {
		return Rights{}, false, err
	}
	if err := tomlstrict.Decode(string(data), file, &r); err != nil {
		return Rights{}, true, fmt.Errorf("%s is not a usable rights list: %w", file, err)
	}
	if _, err := age.ParseHybridRecipient(r.Recovery); err != nil {
		return Rights{}, true, fmt.Errorf("%s: recovery is not a public age key (it starts with age1)", file)
	}
	for name, id := range r.Identity {
		if name == Shared || !identityName.MatchString(name) {
			return Rights{}, true, fmt.Errorf("%s: an identity's name is not usable", file)
		}
		for _, may := range id.May {
			if !slices.Contains([]string{Refresh, Set, Remove}, may) {
				return Rights{}, true, fmt.Errorf("%s: identity %s: may takes %s, %s and %s", file, name, Refresh, Set, Remove)
			}
		}
	}
	return r, true, nil
}

// Access is what the one who runs a command may do and gets. With no identity it is the owner: everything.
type Access struct {
	Identity string
	Rights   Rights
}

// May says whether the action is allowed.
func (a Access) May(action string) bool {
	return a.Identity == "" || slices.Contains(a.Rights.Identity[a.Identity].May, action)
}

// Gets says whether the files of the named identity (or Shared) are this one's.
func (a Access) Gets(identity string) bool {
	return a.Identity == "" || identity == Shared || identity == a.Identity
}

// GetsKey says whether the file of secrets/keys is this one's.
func (a Access) GetsKey(name string) bool {
	return a.Identity == "" || slices.Contains(a.Rights.SharedKeys, name) || slices.Contains(a.Rights.Identity[a.Identity].Keys, name)
}

// Names are shared and every identity the rights list names, in order.
func (r Rights) Names() []string {
	var names []string
	for name := range r.Identity {
		names = append(names, name)
	}
	slices.Sort(names)
	return append([]string{Shared}, names...)
}

// EnvFile is a dotenv file of the repository and the file of the computer's secrets folder that it fills.
type EnvFile struct {
	Repo     string // slash path from the root
	Local    string // file name in the computer's secrets folder
	Identity string // the identity whose file it is, or Shared
	Sealed   bool   // it is encrypted
}

// EnvFiles are the dotenv files for shared and each identity of the rights list, whether or not they are there.
func (r Rights) EnvFiles() []EnvFile {
	var files []EnvFile
	for _, id := range r.Names() {
		plain, sealed := "settings."+id+".env", "secrets."+id+".env"
		if id == Shared {
			plain, sealed = "settings.env", "secrets.env"
		}
		files = append(files,
			EnvFile{Repo: path.Join(Settings, id+".env"), Local: plain, Identity: id},
			EnvFile{Repo: path.Join(Identities, id+".env"), Local: sealed, Identity: id, Sealed: true})
	}
	return files
}

// KeyNames are the files of secrets/keys.
func KeyNames(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(Keys)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, err
}
