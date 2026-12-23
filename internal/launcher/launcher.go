// Package launcher is what `fomo` and `fomo-agents` share to run a Factory tool at the suite a project pins: the pin
// (a release's manifest.json), the per-user cache of released binaries, the sha256 check on every use, and the placing
// of the launcher itself in a checkout. A release is read over HTTP(S) only through Source.Fetch, so a test gives its own.
package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// Releases is where the suite's releases are published.
const Releases = "https://github.com/efi0ng/efiongs-fomo/releases"

// PinFile is the pin's place inside a project's .fomo: the package's tools manifest.
const PinFile = ".fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json"

// BinDir is the launcher's folder in a checkout: beside .fomo, never inside it, because on Windows a folder holding a
// running program cannot be renamed and `fomo-agents install` swaps .fomo by renaming it.
const BinDir = ".fomo-bin"

// Refusal is a message for the user: the launcher exits 2 with it.
type Refusal struct{ Msg string }

func (r Refusal) Error() string { return r.Msg }

// Missing is a Refusal because the pinned release has no binary for a tool (or for the platform): the release is wanting,
// not the network, so asking again gets the same answer.
type Missing struct{ Refusal }

func (m Missing) Unwrap() error { return m.Refusal }

func refuse(format string, a ...any) error { return Refusal{fmt.Sprintf(format, a...)} }

// Source is where releases are read from.
type Source struct {
	Releases string
	Fetch    func(url string) ([]byte, error)
}

// Default is the public releases, over the network.
func Default() Source { return Source{Releases: Releases, Fetch: HTTPFetch} }

// HTTPFetch reads url over the network; a release is read only through Source.Fetch, which a test replaces.
func HTTPFetch(url string) ([]byte, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (s Source) get(url string) ([]byte, error) {
	data, err := s.Fetch(url)
	if err != nil {
		return nil, refuse("fomo: could not download %s: %v", url, err)
	}
	return data, nil
}

// AssetURL is the address of a release's file.
func (s Source) AssetURL(suite, name string) string {
	return s.Releases + "/download/" + suite + "/" + name
}

// CacheRoot is where released binaries are kept: AFT_CACHE, else `suites` in the Factory's cache folder.
func CacheRoot(getenv func(string) string, goos string, home func() (string, error)) (string, error) {
	if c := getenv("AFT_CACHE"); c != "" {
		return c, nil
	}
	root, err := machinedir.System{GOOS: goos, Getenv: getenv, Home: home}.Cache("suites")
	if err != nil {
		return "", refuse("fomo: no cache folder: %v", err)
	}
	return root, nil
}

// PlatformKey is the manifest's name for a platform; ok is false for one the suite is not built for.
func PlatformKey(goos, goarch string) (key string, ok bool) {
	if !slices.Contains([]string{"windows", "linux", "darwin"}, goos) || !slices.Contains([]string{"amd64", "arm64"}, goarch) {
		return "", false
	}
	return goos + "-" + goarch, true
}

// HasSHA256 reports whether the file at path exists and its sha256 is want.
func HasSHA256(path, want string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == want
}

// File is the manifest's entry for tool on the platform key.
func File(m *manifest.Manifest, tool, key string) (manifest.File, error) {
	t, ok := m.Tools[tool]
	if !ok {
		names := make([]string, 0, len(m.Tools))
		for n := range m.Tools {
			names = append(names, n)
		}
		slices.Sort(names)
		return manifest.File{}, Missing{Refusal{fmt.Sprintf("fomo: no tool %s in the pinned suite %s; it has: %s", tool, m.Suite, strings.Join(names, ", "))}}
	}
	f, ok := t.Files[key]
	if !ok {
		keys := make([]string, 0, len(t.Files))
		for k := range t.Files {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		return manifest.File{}, Missing{Refusal{fmt.Sprintf("fomo: no %s binary for %s; the pinned release has: %s", tool, key, strings.Join(keys, ", "))}}
	}
	return f, nil
}

// Ensure is the path of tool's binary for the platform key, downloaded into the cache on first use. A cached file is
// used only when its sha256 is the pin's, checked on every use; otherwise it is downloaded again and replaced. A
// download whose sha256 differs from the pin is refused and kept nowhere.
func (s Source) Ensure(m *manifest.Manifest, tool, cache, key string) (string, error) {
	f, err := File(m, tool, key)
	if err != nil {
		return "", err
	}
	path := filepath.Join(cache, m.Suite, f.Name)
	if HasSHA256(path, f.SHA256) {
		return path, nil
	}
	url := s.AssetURL(m.Suite, f.Name)
	data, err := s.get(url)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != f.SHA256 {
		return "", refuse("fomo: refused %s: its sha256 is %s, the manifest says %s", url, got, f.SHA256)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	// A temp name and a rename: two runs at once can never leave or run half a file.
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+f.Name+".")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", werr
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil { // release assets carry no mode
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		// Windows cannot replace a program that is running: fine only if another run put the right file there.
		if !HasSHA256(path, f.SHA256) {
			return "", refuse("fomo: %s does not have the pinned sha256 and could not be replaced (%v)", path, err)
		}
	}
	return path, nil
}

// PinPath is the pin beside the executable exe: the .fomo next to its folder, never one in the current folder, so it
// works from a worktree that has none.
func PinPath(exe string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), filepath.FromSlash(PinFile))
}

// LoadPin reads the pin at path.
func LoadPin(path string) (*manifest.Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, refuse("fomo: cannot read the pin %s: %v", path, err)
	}
	defer f.Close()
	m, err := manifest.Read(f)
	if err != nil || m.Suite == "" {
		return nil, refuse("fomo: cannot read the pin %s: not a suite manifest", path)
	}
	return m, nil
}

// Manifest reads the manifest of a release: ref is a suite tag, or "latest". The bytes are returned too, for `pin`,
// which writes them as they are.
func (s Source) Manifest(ref string) (*manifest.Manifest, []byte, error) {
	url := s.AssetURL(ref, "manifest.json")
	if ref == "latest" {
		url = s.Releases + "/latest/download/manifest.json"
	}
	data, err := s.get(url)
	if err != nil {
		return nil, nil, err
	}
	m, err := manifest.Read(strings.NewReader(string(data)))
	if err != nil || m.Suite == "" || m.Tools == nil {
		return nil, nil, refuse("fomo: %s is not a suite manifest", url)
	}
	return m, data, nil
}

func major(version string) string { return strings.SplitN(version, ".", 2)[0] }

// PinReport is a line for the suite and one per tool: old and new version, a MAJOR move marked. A pin's change file
// quotes these lines (internal/pin writes it and judges it).
func PinReport(old, new *manifest.Manifest) []string {
	oldSuite := "(none)"
	var oldTools map[string]manifest.Tool
	if old != nil {
		oldSuite, oldTools = old.Suite, old.Tools
	}
	lines := []string{fmt.Sprintf("suite %s -> %s", oldSuite, new.Suite)}
	names := map[string]bool{}
	for n := range oldTools {
		names[n] = true
	}
	for n := range new.Tools {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)
	for _, n := range sorted {
		before, after := oldTools[n].Version, new.Tools[n].Version
		show := func(v, none string) string {
			if v == "" {
				return none
			}
			return v
		}
		line := fmt.Sprintf("%s %s -> %s", n, show(before, "(new)"), show(after, "(removed)"))
		if before != "" && after != "" && major(before) != major(after) {
			line += "  MAJOR"
		}
		lines = append(lines, line)
	}
	return lines
}

// Pin rewrites the pin at path from the manifest of ref (a suite tag or "latest"), whole and as published, and
// returns the report of what moved and the manifest it was written from.
func (s Source) Pin(path, ref string) ([]string, *manifest.Manifest, error) {
	next, data, err := s.Manifest(ref)
	if err != nil {
		return nil, nil, err
	}
	var old *manifest.Manifest
	if f, err := os.Open(path); err == nil {
		old, _ = manifest.Read(f)
		f.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return nil, nil, err
	}
	return PinReport(old, next), next, nil
}
