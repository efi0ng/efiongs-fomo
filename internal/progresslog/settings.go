package progresslog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/s3"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/sigv4"
)

// UsageError is a mistake in how the tool was called or set up: unusable settings, missing secrets.
type UsageError struct{ Msg string }

func (e UsageError) Error() string { return e.Msg }

func usagef(format string, a ...any) error { return UsageError{fmt.Sprintf(format, a...)} }

// Settings is the [progress] table of the project's factory.toml. Every path is inside the project and is made absolute
// here, from the folder of factory.toml.
type Settings struct {
	Write   string   // the bucket config (cistore's format) of the writing key; for append and link
	Read    string   // the same for the read-only key; for show
	DevPod  string   // the dev-pod settings file, whose [progress] spool is the pod's spool folder
	Folder  string   // the bucket's folder that holds the logs, where the relay stores them
	Cistore []string // the program that relays a spool, with its leading arguments; "cistore" on the path when empty
}

type table struct {
	Write   string   `toml:"write"`
	Read    string   `toml:"read"`
	DevPod  string   `toml:"dev_pod"`
	Folder  string   `toml:"folder"`
	Cistore []string `toml:"cistore"`
}

// LoadSettings reads the [progress] table of the factory.toml at file. A refusal names the file and the key.
func LoadSettings(file string) (Settings, error) {
	var doc struct {
		Progress *table `toml:"progress"`
	}
	meta, err := toml.DecodeFile(file, &doc)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Settings{}, usagef("%s is not there", file)
	case err != nil:
		return Settings{}, usagef("%s cannot be read as TOML", file)
	case doc.Progress == nil:
		return Settings{}, usagef("%s has no [progress] table", file)
	}
	for _, k := range meta.Undecoded() {
		if len(k) > 1 && k[0] == "progress" {
			return Settings{}, usagef("%s: unknown key %s", file, k.String())
		}
	}
	t, dir := doc.Progress, filepath.Dir(file)
	s := Settings{Folder: strings.Trim(t.Folder, "/"), Cistore: t.Cistore}
	for name, p := range map[string]struct {
		in  string
		out *string
	}{"write": {t.Write, &s.Write}, "read": {t.Read, &s.Read}, "dev_pod": {t.DevPod, &s.DevPod}} {
		if p.in == "" {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(p.in)) {
			return Settings{}, usagef("%s: progress.%s is a path inside the project", file, name)
		}
		*p.out = filepath.Join(dir, filepath.FromSlash(p.in))
	}
	if len(s.Cistore) > 0 && strings.ContainsAny(s.Cistore[0], `/\`) && !filepath.IsAbs(s.Cistore[0]) {
		s.Cistore[0] = filepath.Join(dir, filepath.FromSlash(s.Cistore[0]))
	}
	return s, nil
}

// SpoolFolder is the folder the dev-pod settings name as the progress spool ([progress] spool, the one the pod's guard sends
// from), or "". The settings are in every checkout, so
// the folder counts only where it exists: a pod's set-up makes it.
func (s Settings) SpoolFolder() string {
	if s.DevPod == "" {
		return ""
	}
	var doc struct {
		Progress *struct {
			Spool string `toml:"spool"`
		} `toml:"progress"`
	}
	if _, err := toml.DecodeFile(s.DevPod, &doc); err != nil || doc.Progress == nil {
		return ""
	}
	if info, err := os.Stat(doc.Progress.Spool); doc.Progress.Spool != "" && err == nil && info.IsDir() {
		return doc.Progress.Spool
	}
	return ""
}

// OpenBucket is a client for the bucket the config file at configFile names: its [keys] table names the secrets' keys, and
// their values come from the secrets files (given, else SECRETS_FILES). No value is ever in a refusal.
func OpenBucket(configFile string, given, environ []string, home string) (*s3.Client, error) {
	if configFile == "" {
		return nil, usagef("the [progress] table of factory.toml does not name this command's bucket config file")
	}
	var cfg struct {
		Keys struct {
			Endpoint string `toml:"endpoint"`
			Bucket   string `toml:"bucket"`
			KeyID    string `toml:"key_id"`
			Secret   string `toml:"secret"`
		} `toml:"keys"`
	}
	if _, err := toml.DecodeFile(configFile, &cfg); err != nil {
		return nil, usagef("config %s cannot be read", configFile)
	}
	k := cfg.Keys
	if k.Endpoint == "" || k.Bucket == "" || k.KeyID == "" || k.Secret == "" {
		return nil, usagef("config %s: [keys] needs endpoint, bucket, key_id and secret", configFile)
	}
	paths := secretFiles(given, environ, home)
	if len(paths) == 0 {
		return nil, usagef("no secrets files: give --secrets-file or set SECRETS_FILES")
	}
	values, err := secretfile.Load(paths)
	if err != nil {
		return nil, usagef("%v", err)
	}
	var v [4]string
	for i, name := range []string{k.Endpoint, k.Bucket, k.KeyID, k.Secret} {
		if v[i] = values[name]; v[i] == "" {
			return nil, usagef("%s is missing from the secrets files", name)
		}
	}
	client, err := s3.New(v[0], v[1], sigv4.Creds{KeyID: v[2], Secret: v[3]})
	if err != nil {
		return nil, usagef("the bucket's endpoint is not a host name or a URL")
	}
	return client, nil
}

// secretFiles is the secrets files to read: the ones given on the command line, else the ones the SECRETS_FILES pointer in
// the environment names, as cistore chooses them. The values themselves are read only by internal/secretfile.
func secretFiles(given, environ []string, home string) []string {
	var paths []string
	for _, p := range given {
		paths = append(paths, secretfile.Paths(p, environ, home)...)
	}
	if len(given) > 0 {
		return paths
	}
	pointer := ""
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "SECRETS_FILES") {
			pointer = v
		}
	}
	return secretfile.Paths(pointer, environ, home)
}
