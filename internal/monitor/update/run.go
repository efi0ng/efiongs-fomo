package update

import (
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// Project is a listed project as the update needs it: where it is and whether it places the Factory's package.
type Project struct {
	Name     string
	Checkout string
	Identity string // the project's FOMO_IDENTITY for its commands; "" keeps the Monitor's environment
	Agents   bool   // has an [agents] table: it places the Factory's package
	// Box is the box file's folder, not a listed project: its commands run without an inherited identity or file pointers.
	Box bool
}

// Update is one run of the updater. Everything outside the process is a field.
type Update struct {
	Projects []Project
	// Load reads the projects after the Monitor's own step, and returns the failures to name; nil leaves Projects as given.
	Load func() ([]Project, []error)
	// BoxFolder is the folder of the box file this computer names, "" for none: the update keeps its Factory tools current and writes the
	// dev pod settings from there.
	BoxFolder string
	// Tool runs the Factory's tool of a project or of the box file's folder (`fomo <args>` from its own launcher, in its folder) and returns
	// its failure.
	Tool func(p Project, args ...string) error
	// Earlier are the failures of what the update needed before it ran (a refused monitor.toml, a factory.toml that cannot be read), named
	// with the parts that fail.
	Earlier []error
	Source  launcher.Source
	Cache   string // where downloaded programs are kept
	Key     string // this computer's platform in a manifest
	Store   Store
	State   string // the Monitor's folder
	Running string // the release of the running program
	Exe     string // the running program
	// Check asks the downloaded program whether it accepts this PC's monitor.toml; an error is a refusal and nothing is swapped.
	Check   func(program string) error
	Swap    func(newExe string) error
	Repoint func(exe string) error
	Say     func(line string)
}

// moveTo downloads the Monitor of the manifest (its sha256 checked in this run, before it runs), has it check this PC's settings, places it beside the running one and swaps.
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
	// The check runs on the verified download in the program cache, before anything is placed in the kept releases: a refused release takes no
	// Go back slot and nothing already kept is touched.
	if err := u.Check(downloaded); err != nil {
		u.Say("Monitor " + m.Suite + " is held back: " + err.Error())
		return u.hold(m.Suite, err)
	}
	if _, err := u.Store.Place(u.Running, u.Exe); err != nil { // the running one stays here for Go back
		return fmt.Errorf("the running program could not be kept: %w", err)
	}
	if _, err := u.Store.Place(m.Suite, downloaded); err != nil || !launcher.HasSHA256(u.Store.File(m.Suite), file.SHA256) {
		return fmt.Errorf("the new program could not be placed with the sha256 the release names (%v)", err)
	}
	u.Say("Starting Monitor " + m.Suite)
	if err := u.Swap(u.Store.File(m.Suite)); err != nil {
		return u.hold(m.Suite, err)
	}
	u.repoint(m.Suite)
	u.Store.Trim(m.Suite, u.Running)
	return nil
}

// hold keeps a release back from the next runs with its reason, and returns err.
func (u Update) hold(tag string, err error) error {
	s := LoadState(u.State).with(tag, err.Error())
	if saveErr := s.Save(u.State); saveErr != nil {
		u.Say("the update's state was not saved: " + saveErr.Error())
	}
	return err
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
	s := LoadState(u.State).with(u.Running, "")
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
