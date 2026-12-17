package config

import (
	"fmt"
	"regexp"
	"strings"
)

// Operating systems a target may run.
const (
	Linux   = "linux"
	Windows = "windows"
)

// Target is an ssh machine that is no pool pod, a machine file's `[[targets]]` entry: the Factory runs sessions in its
// account. There is no lease, no guard and no idle removal; a pool pod never reads a target.
type Target struct {
	Name    string `toml:"name"`
	Address string `toml:"address"`
	Port    int    `toml:"port"`
	User    string `toml:"user"`
	// KeyFile is the private key that logs in; the machine's ssh_key_file when empty.
	KeyFile string `toml:"key_file"`
	// HostKey is the target's host key as an authorized_keys line ("ssh-ed25519 AAAA..."): a login that meets another is refused
	// before anything is sent.
	HostKey string `toml:"host_key"`
	OS      string `toml:"os"`
	// Folder is where the Factory's files go on the target (its launcher, prompts, model file and receiver).
	Folder string `toml:"folder"`
	// Products maps a repository's name to its clone folder on the target: the account's own clone is used as it is.
	Products map[string]string `toml:"products"`
	// PathFirst are folders put first on the launcher's path: the target's pinned harnesses.
	PathFirst []string `toml:"path_first"`
	// SecretFiles go to this target only; their files are paths on the target.
	SecretFiles []SecretFile `toml:"secret_files"`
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

// Windows is whether the target runs Windows.
func (t Target) Windows() bool { return t.OS == Windows }

var (
	hostKeyRe = regexp.MustCompile(`^ssh-[a-z0-9-]+ [A-Za-z0-9+/=]+$`)
	// A drive, then names: none of the characters a command line or a file name cannot hold, and no trailing slash, which would
	// escape the closing quote of a quoted argument.
	winPathRe  = regexp.MustCompile(`^[A-Za-z]:[\\/][^"%<>|*?\r\n]*[^"%<>|*?\r\n\\/]$`)
	winPathBad = regexp.MustCompile(`(^|[\\/])\.\.([\\/]|$)`)
)

// PathOK is whether p is an absolute plain path on the target's system: a Windows path has a drive and none of the characters
// a command line or a file name cannot hold, a Linux one is the pod's form.
func (t Target) PathOK(p string) bool {
	if t.Windows() {
		return winPathRe.MatchString(p) && !winPathBad.MatchString(p)
	}
	return pathRe.MatchString(p) && !strings.Contains(p, "..")
}

func (c Config) validateTargets() error {
	seen := map[string]bool{}
	for i, t := range c.Targets {
		where := fmt.Sprintf("targets[%d]", i)
		switch {
		case !nameRe.MatchString(t.Name):
			return fmt.Errorf("%s: name is a plain name (letters, digits, . _ -)", where)
		case seen[t.Name]:
			return fmt.Errorf("%s: the name %s is used twice", where, t.Name)
		case t.Address == "" || strings.ContainsAny(t.Address, " \t\"'"):
			return fmt.Errorf("%s: address is needed", where)
		case t.Port <= 0 || t.Port > 65535:
			return fmt.Errorf("%s: port is needed (1 to 65535)", where)
		case !nameRe.MatchString(t.User):
			return fmt.Errorf("%s: user is a user name (letters, digits, . _ -)", where)
		case !hostKeyRe.MatchString(t.HostKey):
			return fmt.Errorf("%s: host_key is the target's host key as one line (\"ssh-ed25519 AAAA...\"): a target is never trusted at first sight", where)
		case t.OS != Linux && t.OS != Windows:
			return fmt.Errorf("%s: os is %s or %s", where, Linux, Windows)
		case !t.PathOK(t.Folder):
			return fmt.Errorf("%s: folder is an absolute plain path on the target", where)
		}
		seen[t.Name] = true
		for repo, dir := range t.Products {
			if !nameRe.MatchString(repo) || !t.PathOK(dir) {
				return fmt.Errorf("%s: products: %q = %q is a repository name and an absolute plain path on the target", where, repo, dir)
			}
		}
		for _, p := range t.PathFirst {
			if !t.PathOK(p) {
				return fmt.Errorf("%s: path_first: %q is not an absolute plain path on the target", where, p)
			}
		}
		if err := c.validateFiles(where+".secret_files", t.SecretFiles, t.PathOK, "an absolute plain path on the target"); err != nil {
			return err
		}
	}
	return nil
}
