package update

import (
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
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
	// Tags is the outside reading Refresh makes; a test gives its own.
	Tags func() ([]string, error)

	mu     sync.Mutex
	newest string // the newest Monitor version in the newest release
	pkgs   []words.PackageRelease
	newPkg string
}

// Refresh reads what is not at hand: the newest release's Monitor, the newest package release, and each project's placed package. The
// Monitor row compares only with a reading that succeeded in this look: one that fails says nothing of what is not known. (The held
// release and its reason come from the state, not from this reading.)
func (v *View) Refresh() {
	newest := ""
	if m, _, err := v.Source.Manifest("latest"); err == nil {
		// A "latest" that is older than the running release (a takedown) or is no release tag is not a newer Monitor: the Last update row says
		// it, the Monitor row does not offer it.
		if m.Tools["monitor"].Version != "" && ValidTag(m.Suite) && !(ValidTag(v.Running) && older(m.Suite, v.Running)) {
			newest = "v" + m.Tools["monitor"].Version
		}
	}
	newPkg := ""
	if tags, err := v.Tags(); err == nil && len(tags) > 0 {
		newPkg = tags[len(tags)-1]
	}
	var pkgs []words.PackageRelease
	for _, p := range v.Projects {
		if !p.Agents {
			continue
		}
		rec, _ := agentproject.Current(p.Checkout, runtime.GOOS != "linux")
		pkgs = append(pkgs, words.PackageRelease{Project: p.Name, Release: words.Release{Tag: rec.Package, Newest: newPkg}})
	}
	v.mu.Lock()
	v.newest, v.pkgs, v.newPkg = newest, pkgs, newPkg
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
	if tag := state.newestHeld(v.Running); tag != "" {
		f.Install = tag
		// The held release's reason is shown with the last run's failure unless that failure already says it (the run that held it).
		if reason := state.Reasons[tag]; reason != "" && !strings.Contains(f.Failure, reason) {
			f.Failure = strings.Join(nonEmpty(f.Failure, reason), "; ")
		}
	}
	return f
}

func nonEmpty(parts ...string) []string {
	return slices.DeleteFunc(parts, func(s string) bool { return s == "" })
}

// PackageTags lists the package's releases, lowest first.
func PackageTags() ([]string, error) { return agentpkg.Tags(agentpkg.DefaultRepo) }
