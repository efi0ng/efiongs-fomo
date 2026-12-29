package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// SecretFile is one source of a file on the pod (mode 600, owned by the work user, never on a command line). The text is
// the caller's environment variable Env, or the local file Path; Keys, Rename and Set make an env-format file from lines
// of a local file. Several entries with the same File merge into the one pod file.
type SecretFile struct {
	Env      string            `toml:"env,omitempty"`      // the caller's variable holding the text
	Path     string            `toml:"path,omitempty"`     // a local file: "~" and "{config}" (the user config folder) expanded, or a key of [files]
	Optional bool              `toml:"optional,omitempty"` // with Path: a missing or empty file is skipped with one line
	Keys     []string          `toml:"keys,omitempty"`     // with Path: send only these lines of the env-format file
	Rename   map[string]string `toml:"rename,omitempty"`   // with Path: send a line's value under another name (FROM = "TO")
	Set      map[string]string `toml:"set,omitempty"`      // lines that are no secret, added as they are (a path on the pod)
	File     string            `toml:"file,omitempty"`     // an absolute path on the pod
}

// LineForm is whether the pod file is made of env-format lines (the entry filters, renames or sets, or shares its file).
func (f SecretFile) LineForm(shared bool) bool {
	return f.Env == "" && (shared || len(f.Keys) > 0 || len(f.Rename) > 0 || len(f.Set) > 0 || f.Path == "")
}

// NeverSend is what the project forbids sending to a pod, checked before one is rented.
type NeverSend struct {
	Files   []string  `toml:"files"`    // a secret file with this name (as written, as expanded, or its file name) is refused
	EqualTo []EqualTo `toml:"equal_to"` // a sent value equal to this key's value in this file is refused
}

// EqualTo names one key of a local file whose value must never be sent.
type EqualTo struct {
	Path string `toml:"path"` // as a secret file's path
	Key  string `toml:"key"`
}

var bareName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// LocalPath is the file a secret file's or never-send path names on this machine: a key of [files], or the path with "~"
// and "{config}" expanded.
func (c Config) LocalPath(p string) (string, error) {
	if bareName.MatchString(p) {
		v, ok := c.Files[p]
		if !ok {
			return "", fmt.Errorf("%q is neither a path nor a key of [files]", p)
		}
		p = v
	}
	return Path(p), nil
}

// Path is a file name of this machine with a leading "~" or "{config}" expanded.
func Path(p string) string {
	switch {
	case p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`):
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	case p == "{config}" || strings.HasPrefix(p, "{config}/") || strings.HasPrefix(p, `{config}\`):
		if dir, err := os.UserConfigDir(); err == nil {
			return filepath.Join(dir, p[len("{config}"):])
		}
	}
	return p
}

func (c Config) validateSecretFiles() error {
	return c.validateFiles("secret_files", c.SecretFiles, func(file string) bool { return pathRe.MatchString(file) && !strings.Contains(file, "..") },
		"an absolute plain path on the pod (letters, digits, . _ - and /, no ..)")
}

// validateFiles holds a list of secret files to the rules of the project's: where names the list in a message, fileOK says
// whether a file is a path the machine that gets it can have, and form says what that is.
// fileError is what is wrong with a list of secret files, with the key at fault.
type fileError struct {
	key string
	error
}

func atKey(key, format string, args ...any) error {
	return &fileError{key, fmt.Errorf(format, args...)}
}

func (c Config) validateFiles(where string, files []SecretFile, fileOK func(string) bool, form string) error {
	envs := map[string]bool{}
	users := map[string][]int{}
	for i, f := range files {
		if !fileOK(f.File) {
			return atKey("file", "%s[%d]: file is %s", where, i, form)
		}
		if err := f.validateSource(where, i, c); err != nil {
			return err
		}
		if f.Env != "" {
			if envs[f.Env] {
				return atKey("env", "%s[%d]: %s is used twice", where, i, f.Env)
			}
			envs[f.Env] = true
		}
		users[f.File] = append(users[f.File], i)
	}
	for file, at := range users {
		if len(at) < 2 {
			continue
		}
		for _, i := range at {
			if files[i].Env != "" {
				return atKey("file", "%s[%d]: %s is used twice (an env entry is the whole file; merge lines with path or set)", where, i, file)
			}
		}
	}
	return nil
}

func (f SecretFile) validateSource(where string, i int, c Config) error {
	switch {
	case f.Env != "" && (f.Path != "" || len(f.Keys) > 0 || len(f.Rename) > 0 || len(f.Set) > 0 || f.Optional):
		return atKey("env", "%s[%d]: env stands alone: path, keys, rename, set and optional go with a path", where, i)
	case f.Env != "" && !envRe.MatchString(f.Env):
		return atKey("env", "%s[%d]: env is a variable name", where, i)
	case f.Env == "" && f.Path == "" && len(f.Set) == 0:
		return atKey("path", "%s[%d]: env, path or set is needed", where, i)
	case f.Path == "" && (len(f.Keys) > 0 || len(f.Rename) > 0 || f.Optional):
		return atKey("path", "%s[%d]: keys, rename and optional need a path", where, i)
	}
	if f.Path != "" {
		if _, err := c.LocalPath(f.Path); err != nil {
			return atKey("path", "%s[%d]: path %w", where, i, err)
		}
	}
	for _, k := range f.Keys {
		if !envRe.MatchString(k) {
			return atKey("keys", "%s[%d]: keys: %q is not a key name", where, i, k)
		}
	}
	for from, to := range f.Rename {
		if !envRe.MatchString(from) || !envRe.MatchString(to) {
			return atKey("rename", "%s[%d]: rename: %q = %q is not a pair of key names", where, i, from, to)
		}
		if len(f.Keys) > 0 && !slices.Contains(f.Keys, from) {
			return atKey("rename", "%s[%d]: rename: %s is not in keys", where, i, from)
		}
	}
	for k := range f.Set {
		if !envRe.MatchString(k) {
			return atKey("set", "%s[%d]: set: %q is not a key name", where, i, k)
		}
	}
	return nil
}

func (n NeverSend) validate() error {
	for _, f := range n.Files {
		if strings.TrimSpace(f) == "" {
			return fmt.Errorf("never_send.files: a name is empty")
		}
	}
	for i, e := range n.EqualTo {
		if e.Path == "" || !envRe.MatchString(e.Key) {
			return fmt.Errorf("never_send.equal_to[%d]: path and key are needed (key is a key name)", i)
		}
	}
	return nil
}
