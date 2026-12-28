package update

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// Auto is the unattended update: the Monitor moves to the newest Factory release first (before any project's file is read, so a slow or
// broken project never holds it back), then the package in each project that has an [agents] table and, on a computer that names a
// box file, the package in that file's folder and the dev pod settings. Every part runs whatever the others do; the failure returned (and
// shown) names each one that failed.
func (u Update) Auto() error {
	failed := u.monitor()
	failed = append(failed, u.Earlier...)
	if u.Load != nil {
		projects, errs := u.Load()
		u.Projects = projects
		failed = append(failed, errs...)
	}
	failed = append(failed, u.projectParts()...)
	err := joinFailures(failed)
	u.finish(err)
	return err
}

func joinFailures(failed []error) error {
	var parts []string
	for _, err := range failed {
		parts = append(parts, err.Error())
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(parts, "; "))
}

// projectParts runs each part of each project and of the box file's folder and returns the failures; a failed part never stops the next.
// The box file's folder takes part where it holds the launcher, and is left alone where it does not, listed as a project or not; its
// package is placed once when it is also a listed project.
func (u Update) projectParts() []error {
	box := Project{Name: "the box file's folder", Checkout: u.BoxFolder, Box: true}
	boxed := u.boxHasLauncher()
	var unread error
	if boxed {
		box.Agents, unread = Tables(u.BoxFolder)
	}
	var failed []error
	place := func(p Project) {
		u.Say("Placing the Factory's package in " + p.Name)
		if err := u.Tool(p, "fomo-agents", "install"); err != nil {
			failed = append(failed, fmt.Errorf("the Factory's package was not placed in %s: %w", p.Name, err))
		}
	}
	for _, p := range u.Projects {
		// `fomo-agents install` without an [agents] table would place the newest package of any version.
		if p.Agents && !((!boxed || box.Agents) && sameFolder(p.Checkout, u.BoxFolder)) {
			place(p)
		}
	}
	if !boxed {
		return failed
	}
	switch {
	case unread != nil:
		failed = append(failed, fmt.Errorf("the Factory's package was not placed in %s, whose factory.toml cannot be read: %w", box.Name, unread))
	case box.Agents:
		place(box)
	}
	u.Say("Writing the dev pod settings")
	if err := u.Tool(box, "ci-box", "dev-pod-settings"); err != nil {
		failed = append(failed, fmt.Errorf("the dev pod settings were not written from %s: %w", box.Name, err))
	}
	return failed
}

// boxHasLauncher is whether the box file's folder can run the Factory's tools; where it names one that cannot, the update's log says so.
func (u Update) boxHasLauncher() bool {
	if u.BoxFolder == "" {
		return false
	}
	path := filepath.Join(u.BoxFolder, launcher.BinDir, launcher.Name(runtime.GOOS))
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return true
	}
	u.Say("The box file's folder has no launcher (" + path + "): the package is not placed there and the dev pod settings are not written")
	return false
}

func sameFolder(a, b string) bool {
	x, xerr := os.Stat(a)
	y, yerr := os.Stat(b)
	return xerr == nil && yerr == nil && os.SameFile(x, y)
}

// newest is the manifest of the newest Factory release, the one the Monitor follows whatever a project's package names. A suite that is not
// a release tag is refused here, so nothing later compares or swaps to it.
func (u Update) newest() (*manifest.Manifest, error) {
	m, _, err := u.Source.Manifest("latest")
	if err != nil {
		return nil, fmt.Errorf("the newest release could not be read: %w", err)
	}
	if !ValidTag(m.Suite) {
		return nil, fmt.Errorf("the newest release names %q, which is not a release: the Monitor is left as it is", m.Suite)
	}
	return m, nil
}

// goesDown is the refusal of a release older than the running one: the Monitor never moves down by itself; Go back is the way.
func (u Update) goesDown(m *manifest.Manifest) error {
	if older(m.Suite, u.Running) {
		return fmt.Errorf("the newest release %s is older than the running %s: the Monitor stays, and Go back is the way down", m.Suite, u.Running)
	}
	return nil
}

// monitor moves to the newest release's Monitor, when that release is newer than the running one, has a different Monitor and has not been
// tried. It returns the failures to name.
func (u Update) monitor() []error {
	if !ValidTag(u.Running) {
		u.Say("This Monitor is not a release build: it does not update itself")
		return nil
	}
	m, err := u.newest()
	if err != nil {
		return []error{err}
	}
	if m.Suite == u.Running {
		u.ensureWayIn()
		return nil
	}
	if err := u.goesDown(m); err != nil {
		return []error{err}
	}
	if LoadState(u.State).Holds(m.Suite) {
		u.Say("Release " + m.Suite + " is not tried again by itself: Install offers it")
		return nil
	}
	// A running release whose manifest is gone (withdrawn) only loses the same-Monitor shortcut: the newer release still comes in. Any other
	// failure to read it is not known to be that: the Monitor is left as it is, like a failed reading of "latest".
	have, _, err := u.Source.Manifest(u.Running)
	switch {
	case err == nil:
		if sha := have.Tools["monitor"].SourceSHA256; sha != "" && sha == m.Tools["monitor"].SourceSHA256 {
			u.Say("Release " + m.Suite + " has the same Monitor as " + u.Running + ": the window stays")
			return nil
		}
	case !withdrawn(err):
		return []error{fmt.Errorf("the running release %s could not be read: %w: the Monitor is left as it is", u.Running, err)}
	}
	if err := u.moveTo(m); err != nil {
		return []error{err}
	}
	return nil
}

// Install is the Install button: the Monitor of the newest release, though it was held back before, and never an older one.
func (u Update) Install() error {
	m, err := u.install()
	u.finish(err)
	if err == nil {
		s := LoadState(u.State).without(m.Suite)
		return s.Save(u.State)
	}
	return err
}

func (u Update) install() (*manifest.Manifest, error) {
	if !ValidTag(u.Running) {
		return nil, fmt.Errorf("this Monitor is not a release build: it is not installed over")
	}
	m, err := u.newest()
	if err == nil && m.Suite == u.Running { // already the newest: nothing to download or swap, only the way in is ensured as Auto does
		u.ensureWayIn()
		return m, nil
	}
	if err == nil {
		err = u.goesDown(m)
	}
	if err == nil {
		err = u.moveTo(m)
	}
	return m, err
}

// ensureWayIn repoints the way in at the running release when its program is kept in the store: an outgoing build may have made the way in
// without what this one adds, and ensuring it is a no-op when nothing differs.
func (u Update) ensureWayIn() {
	if _, err := os.Stat(u.Store.File(u.Running)); err == nil {
		u.repoint(u.Running)
	}
}

// withdrawn says whether a failed reading of a release's manifest is the release being gone (the server's 404), not a network or server
// failure.
func withdrawn(err error) bool { return strings.Contains(err.Error(), "HTTP 404") }
