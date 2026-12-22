package update

import (
	"path/filepath"
	"runtime"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// View is what the "Factory on this PC" lines say: the Monitor and the package of each project with the newest release of each, why the last
// update stopped, and the two buttons. What needs the network or a walk of a checkout is read by Refresh, not at each drawing.
type View struct {
	Store    Store
	State    string
	Running  string // the release of the running program
	Monitor  string // the Monitor's own version, "v1.2.3"
	Projects []Project
	Source   launcher.Source
	// Pin and Tags are the outside readings Refresh makes; a test gives its own.
	Pin  func(p Project) (*manifest.Manifest, error)
	Tags func() ([]string, error)

	mu     sync.Mutex
	newest string // the newest Monitor version in the newest release
	pkgs   []words.PackageRelease
	newPkg string
	pinned string // the release the first project's package names
}

// Refresh reads what is not at hand: the newest release's Monitor, the newest package release, and each project's placed package. A reading
// that fails leaves the last one (or none: nothing is said of what is not known).
func (v *View) Refresh() {
	newest := ""
	if m, _, err := v.Source.Manifest("latest"); err == nil && m.Tools["monitor"].Version != "" {
		newest = "v" + m.Tools["monitor"].Version
	}
	newPkg := ""
	if tags, err := v.Tags(); err == nil && len(tags) > 0 {
		newPkg = tags[len(tags)-1]
	}
	var pkgs []words.PackageRelease
	pinned := ""
	for _, p := range v.Projects {
		if !p.Agents {
			continue
		}
		rec, _ := agentproject.Current(p.Checkout, runtime.GOOS != "linux")
		pkgs = append(pkgs, words.PackageRelease{Project: p.Name, Release: words.Release{Tag: rec.Package, Newest: newPkg}})
		if pin, err := v.Pin(p); err == nil && pinned == "" {
			pinned = pin.Suite
		}
	}
	v.mu.Lock()
	v.newest, v.pkgs, v.newPkg, v.pinned = newest, pkgs, newPkg, pinned
	v.mu.Unlock()
}

// Factory is the words' view of the Factory on this PC now.
func (v *View) Factory() words.Factory {
	v.mu.Lock()
	defer v.mu.Unlock()
	state := LoadState(v.State)
	f := words.Factory{Monitor: words.Release{Tag: v.Monitor, Newest: v.newest}, Packages: v.pkgs, Failure: state.Failure}
	if v.Store.Previous(v.Running) != "" {
		f.Back = v.Store.Previous(v.Running)
	}
	if v.pinned != "" && v.pinned != v.Running && state.Holds(v.pinned) {
		f.Install = v.pinned
	}
	return f
}

// PinOf reads the package manifest a project's package placed in its checkout.
func PinOf(p Project) (*manifest.Manifest, error) {
	return launcher.LoadPin(filepath.Join(p.Checkout, filepath.FromSlash(launcher.PinFile)))
}

// PackageTags lists the package's releases, lowest first.
func PackageTags() ([]string, error) { return agentpkg.Tags(agentpkg.DefaultRepo) }
