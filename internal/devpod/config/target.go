package config

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// Operating systems a target may run.
const (
	Linux   = "linux"
	Windows = "windows"
)

// Target is an ssh machine that is no pool pod, a machine file's `[[targets]]` entry: the Factory runs sessions in its
// account. There is no lease, no guard and no idle removal; a pool pod never reads a target.
type Target struct {
	Name    string `toml:"name,omitempty"`
	Address string `toml:"address,omitempty"`
	Port    int    `toml:"port,omitempty"`
	User    string `toml:"user,omitempty"`
	// KeyFile is the private key that logs in; the machine's ssh_key_file when empty, and `keys/<name>` in the Factory's machine folder when both are.
	KeyFile string `toml:"key_file,omitempty"`
	// HostKey is the target's host key as an authorized_keys line ("ssh-ed25519 AAAA..."): a login that meets another is refused
	// before anything is sent.
	HostKey string `toml:"host_key,omitempty"`
	OS      string `toml:"os,omitempty"`
	// Folder is where the Factory's files go on the target (its launcher, prompts, model file and receiver).
	Folder string `toml:"folder,omitempty"`
	// Products maps a repository's name to its clone folder on the target: the account's own clone is used as it is.
	Products map[string]string `toml:"products,omitempty"`
	// CloneFrom maps a repository's name to the GitHub address ("owner/name") its missing clone comes from; the caller's own origin when a repository is not here.
	CloneFrom map[string]string `toml:"clone_from,omitempty"`
	// PathFirst are folders put first on the launcher's path: the target's pinned harnesses.
	PathFirst []string `toml:"path_first,omitempty"`
	// SecretFiles go to this target only; their files are paths on the target.
	SecretFiles []SecretFile `toml:"secret_files,omitempty"`
}

// Target is the entry named name.
func (c Config) Target(name string) (Target, error) {
	for _, t := range c.Targets {
		if t.Name == name {
			return t, nil
		}
	}
	return Target{}, fmt.Errorf("the machine file has no [[targets]] entry named %q", name)
}

// TargetKey is the private key that logs in to t: its own, else the machine's ssh_key_file, else the Factory's `keys/<target>` file. "" when no folder can be
// worked out. The result is not yet expanded (see Path).
func (c Config) TargetKey(t Target) string {
	if t.KeyFile != "" {
		return t.KeyFile
	}
	if c.SSHKeyFile != "" {
		return c.SSHKeyFile
	}
	keys, err := machinedir.Current().Keys()
	if err != nil {
		return ""
	}
	return filepath.Join(keys, t.Name)
}

// ProductOrder is the target's products' repository names in the one fixed order, by name, wherever the Factory takes them
// all; the first product is the first of them.
func (t Target) ProductOrder() []string {
	names := make([]string, 0, len(t.Products))
	for name := range t.Products {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ProductDir is a repository's clone folder on the target: its folder in products, else `<folder>/<repo>` (`<folder>\<repo>` on
// Windows). false when repo is no plain name or the default is no plain path inside the folder.
func (t Target) ProductDir(repo string) (string, bool) {
	if dir, ok := t.Products[repo]; ok {
		return dir, true
	}
	if !nameRe.MatchString(repo) || strings.Trim(repo, ".") == "" {
		return "", false
	}
	sep := "/"
	if t.Windows() {
		sep = `\`
	}
	dir := t.Folder + sep + repo
	return dir, t.PathOK(dir)
}

// WithProducts is t with each of repos in its products, at its ProductDir; a repository with none is refused.
func (t Target) WithProducts(repos []string) (Target, error) {
	out := maps.Clone(t.Products)
	if out == nil {
		out = map[string]string{}
	}
	for _, repo := range repos {
		dir, ok := t.ProductDir(repo)
		if !ok {
			return t, fmt.Errorf("the product %s has no folder in the target %s's entry, and its name makes no plain folder under %s", repo, t.Name, t.Folder)
		}
		out[repo] = dir
	}
	t.Products = out
	return t, nil
}

// Windows is whether the target runs Windows.
func (t Target) Windows() bool { return t.OS == Windows }

var (
	hostKeyRe = regexp.MustCompile(`^ssh-[a-z0-9-]+ [A-Za-z0-9+/=]+$`)
	// A drive, then names: none of the characters a command line or a file name cannot hold, and no trailing slash, which would
	// escape the closing quote of a quoted argument.
	winPathRe  = regexp.MustCompile(`^[A-Za-z]:[\\/][^"%<>|*?\r\n]*[^"%<>|*?\r\n\\/]$`)
	winPathBad = regexp.MustCompile(`(^|[\\/])\.\.([\\/]|$)`)
	cloneRe    = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
)

// PathOK is whether p is an absolute plain path on the target's system: a Windows path has a drive and none of the characters
// a command line or a file name cannot hold, a Linux one is the pod's form.
func (t Target) PathOK(p string) bool {
	if t.Windows() {
		return winPathRe.MatchString(p) && !winPathBad.MatchString(p)
	}
	return pathRe.MatchString(p) && !strings.Contains(p, "..")
}

// validateCloneFrom refuses a repository that is no plain name, and an address that is not "owner/name".
func validateCloneFrom(where string, m map[string]string) error {
	for repo, addr := range m {
		if !nameRe.MatchString(repo) || !cloneRe.MatchString(addr) {
			return fmt.Errorf("%s: clone_from: %q = %q is a repository name and an address of the form owner/name", where, repo, addr)
		}
	}
	return nil
}

func (c Config) validateTargets() error {
	seen := map[string]bool{}
	for i, t := range c.Targets {
		if key, err := c.validateTarget(fmt.Sprintf("targets[%d]", i), t, seen); err != nil {
			return &TargetError{Entry: entryName(i, t.Name), Key: key, err: err}
		}
		seen[t.Name] = true
	}
	return nil
}

// validateTarget gives the key that is at fault with what is wrong with it; the message may quote the value, the key never does.
func (c Config) validateTarget(where string, t Target, seen map[string]bool) (string, error) {
	switch {
	case !nameRe.MatchString(t.Name):
		return "name", fmt.Errorf("%s: name is a plain name (letters, digits, . _ -)", where)
	case seen[t.Name]:
		return "name", fmt.Errorf("%s: the name %s is used twice", where, t.Name)
	case t.Address == "" || strings.ContainsAny(t.Address, " \t\"'"):
		return "address", fmt.Errorf("%s: address is needed", where)
	case t.Port <= 0 || t.Port > 65535:
		return "port", fmt.Errorf("%s: port is needed (1 to 65535)", where)
	case !nameRe.MatchString(t.User):
		return "user", fmt.Errorf("%s: user is a user name (letters, digits, . _ -)", where)
	case !hostKeyRe.MatchString(t.HostKey):
		return "host_key", fmt.Errorf("%s: host_key is the target's host key as one line (\"ssh-ed25519 AAAA...\"): a target is never trusted at first sight", where)
	case t.OS != Linux && t.OS != Windows:
		return "os", fmt.Errorf("%s: os is %s or %s", where, Linux, Windows)
	case !t.PathOK(t.Folder):
		return "folder", fmt.Errorf("%s: folder is an absolute plain path on the target", where)
	}
	for repo, dir := range t.Products {
		if !nameRe.MatchString(repo) || !t.PathOK(dir) {
			return "products", fmt.Errorf("%s: products: %q = %q is a repository name and an absolute plain path on the target", where, repo, dir)
		}
	}
	if err := validateCloneFrom(where, t.CloneFrom); err != nil {
		return "clone_from", err
	}
	for _, p := range t.PathFirst {
		if !t.PathOK(p) {
			return "path_first", fmt.Errorf("%s: path_first: %q is not an absolute plain path on the target", where, p)
		}
	}
	if err := c.validateFiles(where+".secret_files", t.SecretFiles, t.PathOK, "an absolute plain path on the target"); err != nil {
		var at *fileError
		if errors.As(err, &at) {
			return "secret_files." + at.key, err
		}
		return "secret_files", err
	}
	return "", nil
}
