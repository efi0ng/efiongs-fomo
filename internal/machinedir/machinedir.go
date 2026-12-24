// Package machinedir is where the Factory keeps its own files on one computer: one base folder, shared by every project
// built there, with a subfolder for each kind of file, and a cache folder for what can be downloaded again. Windows keeps
// the base in the local app data folder (the web view's profile and the logins are not for roaming); Mac and Linux keep
// it in the user's config folder, beside the settings files, which never use a folder of these names.
package machinedir

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// name is the Factory's folder in each of the user's folders.
const name = "efiongs-fomo"

// System is the part of an environment the folders are worked out from; a test gives it a fake one.
type System struct {
	GOOS   string
	Getenv func(string) string
	Home   func() (string, error)
}

// Current is this computer.
func Current() System {
	return System{GOOS: runtime.GOOS, Getenv: os.Getenv, Home: os.UserHomeDir}
}

// Lookup reads names from a KEY=VALUE list as a process environment is read: an empty value is unset, a later entry wins
// and, on Windows, names match in any case. Every reader of an injected environment goes through it.
func Lookup(goos string, environ []string) func(string) string {
	values := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" && v != "" {
			values[Fold(goos, k)] = v
		}
	}
	return func(name string) string { return values[Fold(goos, name)] }
}

// Fold makes an environment name comparable: Windows names are not case-sensitive.
func Fold(goos, name string) string {
	if goos == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// Base is the Factory's machine folder. A relative XDG_CONFIG_HOME is ignored, as the XDG rules say.
func (s System) Base() (string, error) {
	switch s.GOOS {
	case "windows":
		return s.windowsLocal()
	case "darwin":
		return s.homeJoin("Library", "Application Support", name)
	}
	if x := s.Getenv("XDG_CONFIG_HOME"); s.IsAbs(x) {
		return filepath.Join(x, name), nil
	}
	return s.homeJoin(".config", name)
}

// Secrets holds the settings and secrets files, Logins the model logins, CI the PC's CI box logins, Backup a move's
// backups and Keys the target accounts' keys.
func (s System) Secrets() (string, error) { return s.sub("secrets") }
func (s System) Logins() (string, error)  { return s.sub("logins") }
func (s System) CI() (string, error)      { return s.sub("ci") }
func (s System) Backup() (string, error)  { return s.sub("backup") }
func (s System) Keys() (string, error)    { return s.sub("keys") }

// HostFileName is the file that marks a Factory host. It sits in the base folder beside secrets/, never inside it: it
// holds no secret and no layered settings lookup reads it.
const HostFileName = "host.toml"

// HostFiles are the places of the host file, the user's own first, then the machine-wide one (`/etc/efiongs-fomo` on Linux
// and macOS, `%ProgramData%\efiongs-fomo` on Windows), which is read only when the user's is absent, so a file written
// once by root or an administrator holds for every user of a pod. A place that cannot be worked out is left out.
func (s System) HostFiles() []string {
	var files []string
	if base, err := s.Base(); err == nil {
		files = append(files, filepath.Join(base, HostFileName))
	}
	if s.GOOS == "windows" {
		if p := s.Getenv("ProgramData"); p != "" {
			files = append(files, filepath.Join(p, name, HostFileName))
		}
	} else {
		files = append(files, filepath.Join("/etc", name, HostFileName))
	}
	return files
}

// LinuxHostFile and LinuxMachineHostFile are the host file's places on a Linux machine other than this one (a box or a pod
// reached over ssh), as slash paths whatever system the caller runs on: the home's own file, and the machine-wide one.
func LinuxHostFile(home string) string { return path.Join(home, ".config", name, HostFileName) }
func LinuxMachineHostFile() string     { return path.Join("/etc", name, HostFileName) }

// State is a program's state folder, <base>/state/<program>; with no program, the folder that holds them all.
func (s System) State(program string) (string, error) {
	base, err := s.sub("state")
	if err != nil || program == "" {
		return base, err
	}
	return filepath.Join(base, program), nil
}

// Cache is a folder for what can be downloaded again, <cache>/<sub>: the cache folder is `cache` in the base on Windows
// and `efiongs-fomo` in the user's cache folder elsewhere. With no sub, the cache folder itself.
func (s System) Cache(sub string) (string, error) {
	var dir string
	var err error
	switch s.GOOS {
	case "windows":
		dir, err = s.sub("cache")
	case "darwin":
		dir, err = s.homeJoin("Library", "Caches", name)
	default:
		if x := s.Getenv("XDG_CACHE_HOME"); s.IsAbs(x) {
			dir = filepath.Join(x, name)
		} else {
			dir, err = s.homeJoin(".cache", name)
		}
	}
	if err != nil || sub == "" {
		return dir, err
	}
	return filepath.Join(dir, sub), nil
}

// Prefer is the rule for a folder that holds state and has moved: the old place while it exists and the new one does
// not, else the new one. Nothing is moved, copied or deleted, so no file lands where a project's deny rules do not reach.
func Prefer(newPath, oldPath string) string {
	if oldPath != "" && exists(oldPath) && !exists(newPath) {
		return oldPath
	}
	return newPath
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s System) sub(folder string) (string, error) {
	base, err := s.Base()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, folder), nil
}

func (s System) windowsLocal() (string, error) {
	if l := s.Getenv("LOCALAPPDATA"); l != "" {
		return filepath.Join(l, name), nil
	}
	return s.homeJoin("AppData", "Local", name)
}

func (s System) homeJoin(parts ...string) (string, error) {
	h, err := s.Home()
	if err != nil {
		return "", errors.New("no folder for the Factory's files: " + err.Error())
	}
	if h == "" {
		return "", errors.New("no folder for the Factory's files: no home folder")
	}
	return filepath.Join(append([]string{h}, parts...)...), nil
}

// IsAbs says whether path is absolute on this System's GOOS as well as the running one's: a fake Linux System on a Windows host
// takes "/srv" and the host's own "C:\\x" as absolute (on Linux the two tests are one).
func (s System) IsAbs(path string) bool {
	if s.GOOS == "windows" {
		return filepath.IsAbs(path)
	}
	return strings.HasPrefix(path, "/") || filepath.IsAbs(path)
}
