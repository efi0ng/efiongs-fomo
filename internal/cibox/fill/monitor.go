package fill

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

const (
	monitorName = "monitor.toml"
	pointerName = "ci-box.toml"
)

// monitorList is the repository's one list of what every computer's Monitor shows: all of the Monitor's file but where
// this computer keeps things.
type monitorList struct {
	Droplet     string           `toml:"droplet" optional:"true"`
	DailyLimits *settings.Limits `toml:"daily_limits"`
	Projects    []listedProject  `toml:"project"`
}

type listedProject struct {
	Name       string `toml:"name"`
	Repository string `toml:"repository"`
	Landing    bool   `toml:"landing"`
	Identity   string `toml:"identity" optional:"true"`
}

// monitorFile is this computer's Monitor file, written again from the repository's list. Every key the list does not
// speak of stays as it is.
type monitorFile struct {
	p     *plan
	raw   map[string]any // as it will be written
	here  settings.File  // as it was read
	fresh bool           // there is no file yet
}

// added notes what the list adds to a file that is there; a new file is named once, as a whole.
func (m *monitorFile) added(what string) {
	if !m.fresh {
		m.p.missing = append(m.p.missing, monitorName+" "+what)
	}
}

func (m *monitorFile) differ(what string) bool {
	return m.p.takes(monitorName+" "+what, monitorName)
}

// planMonitor writes the Monitor's file from the repository's list: the Droplet, the daily limits and each project with
// the path its copy has here, from the file already there or from checkouts. A project with no copy is left out and
// named. What the file has and the list does not is kept and named.
func (s *session) planMonitor(p *plan, checkouts map[string]string) error {
	source := s.repo(opsrepo.MonitorFile)
	data, err := os.ReadFile(source)
	if errors.Is(err, fs.ErrNotExist) {
		if len(checkouts) > 0 {
			return errors.New("the repository has no " + opsrepo.MonitorFile + ", so --checkout names nothing: nothing was written")
		}
		return nil
	}
	if err != nil {
		return err
	}
	var list monitorList
	if err := tomlstrict.Decode(string(data), source, &list); err != nil {
		return fmt.Errorf("%s is not a usable list of projects (%w): nothing was written", source, err)
	}
	for name := range checkouts {
		if !slices.ContainsFunc(list.Projects, func(l listedProject) bool { return l.Name == name }) {
			return errors.New("--checkout names a project that is not in " + opsrepo.MonitorFile + ": nothing was written")
		}
	}
	config := s.Where.ConfigDir()
	if config == "" {
		return errors.New("this user has no settings folder for the Monitor's file")
	}
	file := filepath.Join(config, "efiongs-fomo", "monitor", monitorName)
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	m := &monitorFile{p: p, raw: map[string]any{}, fresh: len(old) == 0}
	var was map[string]any
	// A parse error may quote a value, so none is passed on.
	for _, into := range []any{&m.raw, &m.here, &was} {
		if _, err := toml.Decode(string(old), into); err != nil {
			return errors.New(file + " is not TOML this release reads: nothing was written")
		}
	}
	m.droplet(list.Droplet)
	m.limits(list.DailyLimits)
	out, err := s.projects(m, list.Projects, checkouts)
	if err != nil || len(out) == 0 {
		return err // a Monitor's file with no project is refused
	}
	m.raw["project"] = out
	var text bytes.Buffer
	if err := toml.NewEncoder(&text).Encode(m.raw); err != nil {
		return err
	}
	var now map[string]any
	if _, err := toml.Decode(text.String(), &now); err != nil {
		return err
	}
	// A file that says the same already keeps its comments.
	if !reflect.DeepEqual(was, now) {
		if m.fresh {
			p.missing = append(p.missing, monitorName)
		}
		p.put(file, text.Bytes())
	}
	return nil
}

func (m *monitorFile) droplet(listed string) {
	switch here := m.here.Droplet; {
	case listed == here:
	case listed == "":
		m.p.only = append(m.p.only, monitorName+" droplet")
	case here == "":
		m.added("droplet")
		m.raw["droplet"] = listed
	case m.differ("droplet"):
		m.raw["droplet"] = listed
	}
}

// limits settles each daily limit on its own; 0 is a limit that is not set.
func (m *monitorFile) limits(listed *settings.Limits) {
	var want, here settings.Limits
	if listed != nil {
		want = *listed
	}
	if m.here.DailyLimits != nil {
		here = *m.here.DailyLimits
	}
	table, _ := m.raw["daily_limits"].(map[string]any)
	if table == nil {
		table = map[string]any{}
	}
	for _, l := range []struct {
		key        string
		want, here float64
	}{{"spend_usd", want.Spend, here.Spend}, {"model_usd", want.Model, here.Model}} {
		what := "daily_limits " + l.key
		switch {
		case l.want == l.here:
		case l.want == 0:
			m.p.only = append(m.p.only, monitorName+" "+what)
		case l.here == 0:
			m.added(what)
			table[l.key] = l.want
		case m.differ(what):
			table[l.key] = l.want
		}
	}
	if len(table) > 0 {
		m.raw["daily_limits"] = table
	}
}

// projects are the file's projects: the list's that have a copy here, then the file's own that the list does not have.
func (s *session) projects(m *monitorFile, listed []listedProject, checkouts map[string]string) ([]map[string]any, error) {
	projects, _ := m.raw["project"].([]map[string]any)
	matched := make([]bool, len(projects))
	find := func(key, want string) int {
		return slices.IndexFunc(projects, func(p map[string]any) bool {
			v, _ := p[key].(string)
			return strings.EqualFold(v, want)
		})
	}
	var out []map[string]any
	for _, want := range listed {
		i := find("name", want.Name)
		if i < 0 {
			i = find("repository", want.Repository)
		}
		entry, fresh := map[string]any{}, true
		if i >= 0 && !matched[i] {
			entry, matched[i], fresh = projects[i], true, false
		}
		if path, ok := checkouts[want.Name]; ok {
			abs := secretfile.Paths(path, s.Where.Environ, s.Where.Home)
			if len(abs) != 1 || !filepath.IsAbs(abs[0]) {
				return nil, errors.New("--checkout takes an absolute path: nothing was written")
			}
			entry["checkout"] = filepath.ToSlash(abs[0])
		}
		if path, _ := entry["checkout"].(string); path == "" {
			m.p.noCopy = append(m.p.noCopy, want.Name)
			continue
		}
		if fresh {
			m.added("project " + want.Name)
		}
		set := func(key string, value any) {
			old, there := entry[key]
			switch {
			case reflect.DeepEqual(old, value) || !there && value == "":
			case fresh:
				entry[key] = value
			case !there:
				m.added("project " + want.Name + " " + key)
				entry[key] = value
			case m.differ("project " + want.Name + " " + key):
				entry[key] = value
			}
		}
		set("name", want.Name)
		set("repository", want.Repository)
		set("landing", want.Landing)
		set("identity", want.Identity)
		out = append(out, entry)
	}
	for i, p := range projects {
		if !matched[i] {
			name, _ := p["name"].(string)
			m.p.only = append(m.p.only, monitorName+" project "+name)
			out = append(out, p)
		}
	}
	return out, nil
}

// planPointer names the box file in this computer's ci-box.toml, so a command needs no --box.
func (s *session) planPointer(p *plan) error {
	config := s.Where.ConfigDir()
	if config == "" || s.BoxFile == "" {
		return nil
	}
	file := filepath.Join(config, "efiongs-fomo", pointerName)
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var doc struct {
		BoxFile string `toml:"box_file"`
	}
	if _, err := toml.Decode(string(old), &doc); err != nil {
		return errors.New(file + " is not TOML: nothing was written")
	}
	if doc.BoxFile == "" {
		p.missing = append(p.missing, pointerName)
	} else {
		named := doc.BoxFile
		if rest, ok := strings.CutPrefix(named, "~/"); ok {
			named = filepath.Join(s.Where.Home, rest)
		}
		a, errA := os.Stat(named)
		b, errB := os.Stat(s.BoxFile)
		if errA == nil && errB == nil && os.SameFile(a, b) || !p.takes(pointerName, pointerName) {
			return nil
		}
	}
	var text bytes.Buffer
	if err := toml.NewEncoder(&text).Encode(map[string]string{"box_file": filepath.ToSlash(s.BoxFile)}); err != nil {
		return err
	}
	p.put(file, text.Bytes())
	return nil
}
