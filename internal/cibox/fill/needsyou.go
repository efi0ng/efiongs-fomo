package fill

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// computerCopy is the computer's own needs-you, outside the Factory's folders; old is whether it is another than the
// pinned release's.
type computerCopy struct {
	path string
	old  bool
}

const needsYouTool = "needs-you"

// needsYou finds the computer's own copy in ~/.local/bin. A computer with none gets none.
func (s *session) needsYou() (computerCopy, error) {
	name := needsYouTool
	if s.Where.GOOS == "windows" {
		name += ".exe"
	}
	c := computerCopy{path: filepath.Join(s.Where.Home, ".local", "bin", name)}
	if info, err := os.Stat(c.path); err != nil || !info.Mode().IsRegular() {
		return c, nil
	}
	m, key, err := s.pin()
	if err != nil {
		s.say("%s is not checked against the pin: %v", c.path, err)
		return c, nil
	}
	f, err := launcher.File(m, needsYouTool, key)
	if err != nil {
		return c, err
	}
	c.old = !launcher.HasSHA256(c.path, f.SHA256)
	return c, nil
}

// pinnedNeedsYou is the pinned release's program, checked.
func (s *session) pinnedNeedsYou() ([]byte, error) {
	m, key, err := s.pin()
	if err != nil {
		return nil, err
	}
	cache, err := s.system.Cache("suites")
	if err != nil {
		return nil, err
	}
	path, err := launcher.Source{Releases: launcher.Releases, Fetch: s.Fetch}.Ensure(m, needsYouTool, cache, key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// replaceProgram puts data at path by rename, since the old program may be running: where the system does not rename
// over a running one (Windows), the old one is moved aside first and removed if it lets itself be.
func replaceProgram(path string, data []byte) error {
	stage, err := os.CreateTemp(filepath.Dir(path), ".needs-you.*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	_, werr := stage.Write(data)
	if err := errors.Join(werr, stage.Close(), os.Chmod(stage.Name(), 0o755)); err != nil {
		return err
	}
	if err := os.Rename(stage.Name(), path); err == nil {
		return nil
	}
	aside := stage.Name() + ".old"
	if err := os.Rename(path, aside); err != nil {
		return err
	}
	if err := os.Rename(stage.Name(), path); err != nil {
		return errors.Join(err, os.Rename(aside, path))
	}
	_ = os.Remove(aside) // a running program stays until it ends
	return nil
}

// pin is the release the repository's pin names, and this system's key in it.
func (s *session) pin() (*manifest.Manifest, string, error) {
	key, ok := launcher.PlatformKey(s.Where.GOOS, runtime.GOARCH)
	if !ok {
		return nil, "", errors.New("the suite is not built for this system")
	}
	m, err := launcher.LoadPin(filepath.Join(s.root, filepath.FromSlash(launcher.PinFile)))
	return m, key, err
}
