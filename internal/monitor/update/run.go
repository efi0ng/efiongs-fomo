package update

import (
	"fmt"
	"os"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// Project is a listed project as the update needs it: where it is and which of the Factory's tables its factory.toml has.
type Project struct {
	Name     string
	Checkout string
	Identity string // the project's FOMO_IDENTITY for its commands; "" keeps the Monitor's environment
	Agents   bool   // has an [agents] table: it places the Factory's package
	Box      bool   // has a [ci_box] table: it has dev pod settings
}

// Update is one run of the updater. Everything outside the process is a field.
type Update struct {
	Projects []Project
	// Tool runs the Factory's tool of a project (`fomo <args>` from its own launcher, in its checkout) and returns its failure.
	Tool func(p Project, args ...string) error
	// Pin is the package manifest a project's package places in its checkout: the release it names.
	Pin     func(p Project) (*manifest.Manifest, error)
	Source  launcher.Source
	Cache   string // where downloaded programs are kept
	Key     string // this computer's platform in a manifest
	Store   Store
	State   string // the Monitor's folder
	Running string // the release of the running program
	Exe     string // the running program
	Swap    func(newExe string) error
	Repoint func(exe string) error
	Say     func(line string)
}

// Auto is the unattended update: the package in each project that has an [agents] table, the dev pod settings of each project that has a
// [ci_box] table, then the Monitor the first of those projects' package names. The first part to fail stops the run and is the reason shown.
func (u Update) Auto() error {
	err := u.parts()
	u.finish(err)
	return err
}

func (u Update) parts() error {
	var first *Project
	for i, p := range u.Projects {
		if !p.Agents {
			continue // `fomo-agents install` without an [agents] table would place the newest package of any version
		}
		if first == nil {
			first = &u.Projects[i]
		}
		u.Say("Placing the Factory's package in " + p.Name)
		if err := u.Tool(p, "fomo-agents", "install"); err != nil {
			return fmt.Errorf("the Factory's package was not placed in %s: %w", p.Name, err)
		}
	}
	for _, p := range u.Projects {
		if !p.Box {
			continue
		}
		u.Say("Writing the dev pod settings for " + p.Name)
		if err := u.Tool(p, "ci-box", "dev-pod-settings"); err != nil {
			return fmt.Errorf("the dev pod settings were not written for %s: %w", p.Name, err)
		}
	}
	if first == nil {
		u.Say("No listed project places the Factory's package: the Monitor is left as it is")
		return nil
	}
	pin, err := u.Pin(*first)
	if err != nil {
		return fmt.Errorf("the release %s names is not known: %w", first.Name, err)
	}
	return u.monitor(pin)
}

// monitor moves to the Monitor of the suite the package names, when that Monitor is not the running one and has not been tried.
func (u Update) monitor(pin *manifest.Manifest) error {
	if !ValidTag(u.Running) {
		u.Say("This Monitor is not a release build: it does not update itself")
		return nil
	}
	if pin.Suite == u.Running {
		// An outgoing build may have made the way in without what this one adds: ensuring it is a no-op when nothing differs.
		if _, err := os.Stat(u.Store.File(u.Running)); err == nil {
			u.repoint(u.Running)
		}
		return nil
	}
	if LoadState(u.State).Holds(pin.Suite) {
		u.Say("Release " + pin.Suite + " is not tried again by itself: Install offers it")
		return nil
	}
	have, _, err := u.Source.Manifest(u.Running)
	if err != nil {
		return fmt.Errorf("the running release %s could not be read: %w", u.Running, err)
	}
	if have.Tools["monitor"].SourceSHA256 == pin.Tools["monitor"].SourceSHA256 && have.Tools["monitor"].SourceSHA256 != "" {
		u.Say("Release " + pin.Suite + " has the same Monitor as " + u.Running + ": the window stays")
		return nil
	}
	return u.moveTo(pin)
}

// Install is the Install button: the Monitor of the release the package names, though it was held back before.
func (u Update) Install(first Project) error {
	if !first.Agents {
		return fmt.Errorf("no listed project places the Factory's package, so no release is named")
	}
	pin, err := u.Pin(first)
	if err == nil {
		err = u.moveTo(pin)
	}
	u.finish(err)
	if err == nil {
		s := LoadState(u.State).without(pin.Suite)
		return s.Save(u.State)
	}
	return err
}

// moveTo downloads the Monitor of the manifest (its sha256 checked in this run, before it runs), places it beside the running one and swaps.
func (u Update) moveTo(m *manifest.Manifest) error {
	if !ValidTag(m.Suite) {
		return fmt.Errorf("%q is not a release", m.Suite)
	}
	file, err := launcher.File(m, "monitor", u.Key)
	if err != nil {
		return err
	}
	downloaded, err := u.Source.Ensure(m, "monitor", u.Cache, u.Key)
	if err != nil {
		return err
	}
	if _, err := u.Store.Place(u.Running, u.Exe); err != nil { // the running one stays here for Go back
		return fmt.Errorf("the running program could not be kept: %w", err)
	}
	if _, err := u.Store.Place(m.Suite, downloaded); err != nil || !launcher.HasSHA256(u.Store.File(m.Suite), file.SHA256) {
		return fmt.Errorf("the new program could not be placed with the sha256 the release names (%v)", err)
	}
	u.Say("Starting Monitor " + m.Suite)
	if err := u.Swap(u.Store.File(m.Suite)); err != nil {
		s := LoadState(u.State).with(m.Suite)
		_ = s.Save(u.State)
		return err
	}
	u.repoint(m.Suite)
	u.Store.Trim(m.Suite, u.Running)
	return nil
}

// Back is the Go back button: the release before the running one starts, once its sha256 is checked against its release, and the one left is not installed again by itself.
func (u Update) Back() error {
	prev := u.Store.Previous(u.Running)
	if prev == "" {
		return fmt.Errorf("there is no earlier release to go back to")
	}
	u.Say("Going back to Monitor " + prev)
	if err := u.verified(prev); err != nil {
		u.finish(err)
		return err
	}
	if err := u.Swap(u.Store.File(prev)); err != nil {
		u.finish(err)
		return err
	}
	u.repoint(prev)
	s := LoadState(u.State).with(u.Running)
	s.Failure = ""
	return s.Save(u.State)
}

// repoint points the way in at the release now running; a failure is said, since the window runs either way and the next update tries again.
func (u Update) repoint(tag string) {
	if err := u.Repoint(u.Store.File(tag)); err != nil {
		u.Say("The desktop entry still starts the earlier Monitor: " + err.Error())
	}
}

// verified checks the kept program of a release against the sha256 its release's manifest names, in this run, before it runs.
func (u Update) verified(tag string) error {
	if u.Source.Fetch == nil {
		return fmt.Errorf("the release %s could not be checked: no way to read its manifest", tag)
	}
	m, _, err := u.Source.Manifest(tag)
	if err != nil {
		return fmt.Errorf("the release %s could not be checked: %w", tag, err)
	}
	file, err := launcher.File(m, "monitor", u.Key)
	if err != nil {
		return err
	}
	if !launcher.HasSHA256(u.Store.File(tag), file.SHA256) {
		return fmt.Errorf("the kept program of %s is not the one its release names", tag)
	}
	return nil
}

// finish saves why the run stopped, or clears it.
func (u Update) finish(err error) {
	s := LoadState(u.State)
	s.Failure = ""
	if err != nil {
		s.Failure = err.Error()
	}
	if err := s.Save(u.State); err != nil {
		u.Say("the update's state was not saved: " + err.Error())
	}
}
