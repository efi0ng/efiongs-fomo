// Package agentplace puts the workflow package's skills and agents into the work user's own harness folders, renders
// each agent for its harness, sets the harness's default model and removes what an earlier placing left that the
// package no longer has. It never writes in the project: the project's root is only read, for what wins over the
// package.
package agentplace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
	"github.com/efi0ng/efiongs-fomo/internal/agentsettings"
)

const mapSkill = "efiongs-fomo-map"

// Request is one placing.
type Request struct {
	PackageDir string
	Layout     agentpkg.Layout
	Config     agentconf.Config
	Dirs       Dirs
	Project    string // the project's root, read only
}

// Result is what happened. Notes are lines for the user (an override, a model name that matches no agent); Entries
// are the models chosen, for the model check.
type Result struct {
	Skills, Agents int // placed for each harness
	Removed        []string
	Notes          []string
	Entries        []agentcheck.Entry
}

// stateFile is what the last install placed: the paths, and per harness what it wrote into the settings file, so
// the next install can take back only that.
type stateFile struct {
	Paths    []string            `json:"paths"`
	Settings map[string]setState `json:"settings,omitempty"`
}

// setState is the default model and the PI extension entry an install set in one harness's settings file.
type setState struct {
	Model     string `json:"model,omitempty"`
	Extension string `json:"extension,omitempty"`
}

func statePath(d Dirs) string { return filepath.Join(d.Home, ".fomo-agents", "placed.json") }

// Install places the package for every harness. A settings file that cannot be merged is left as it is and reported
// in the returned error after everything else is placed.
func Install(r Request) (Result, error) {
	var res Result
	var placed []string
	var settingsErrs []error
	prev := loadState(r.Dirs)
	settings := map[string]setState{}
	agents, err := ReadAgents(r.PackageDir, r.Layout)
	if err != nil {
		return res, err
	}
	res.Skills, res.Agents = len(r.Layout.Skills), len(agents)
	for _, h := range r.Dirs.harnesses() {
		cfg := r.Config.Harness[h.name]
		for _, skill := range r.Layout.Skills {
			dst := filepath.Join(h.skills(), filepath.Base(skill))
			if err := copyTree(filepath.Join(r.PackageDir, skill), dst); err != nil {
				return res, err
			}
			placed = append(placed, dst)
		}
		launcher := filepath.Join(h.skills(), mapSkill, "scripts", "tools.py")
		known := map[string]bool{}
		for _, a := range agents {
			known[a.Name] = true
			model := cfg.Models[a.Name]
			text, err := agentrender.Render(a.Text, agentrender.Options{Harness: h.name, Model: model, MapLauncher: launcher})
			if err != nil {
				return res, fmt.Errorf("%s: %w", a.File, err)
			}
			dst := filepath.Join(h.agents(), a.File)
			if err := writeFile(dst, []byte(text), 0o644); err != nil {
				return res, err
			}
			placed = append(placed, dst)
			if model != "" {
				res.Entries = append(res.Entries, agentcheck.Entry{Harness: h.name, Agent: a.Name, Model: model})
			}
			if projectHas(r.Project, h.projectAgents, a.File) {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: the project defines agent %s itself; the project's wins", h.name, a.Name))
			}
		}
		for _, name := range sortedKeys(cfg.Models) {
			if !known[name] {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: models names agent %s, which the package does not have", h.name, name))
			}
		}
		extra, set, err := settle(r, h, cfg, prev.Settings[h.name], &res)
		placed = append(placed, extra...)
		if set != (setState{}) {
			settings[h.name] = set
		}
		if err != nil {
			settingsErrs = append(settingsErrs, err)
		}
	}
	removed, err := removeStale(r.Dirs, prev.Paths, placed)
	res.Removed = removed
	if err != nil {
		return res, err
	}
	if err := saveState(r.Dirs, placed, settings); err != nil {
		return res, err
	}
	return res, errors.Join(settingsErrs...)
}

// settle sets the harness's default model and, for PI, places and registers the deny-paths extension. It first takes
// back what the last install set and this one does not: the model only while the key still holds the value the tool
// wrote (a value the user changed since is theirs), the extension entry the tool added. The returned setState is what
// is now set by the tool; on a failed merge it stays what it was.
func settle(r Request, h harness, cfg agentconf.Harness, prev setState, res *Result) ([]string, setState, error) {
	file := filepath.Join(h.root, h.settingsFile)
	change := agentsettings.Change{ModelKey: h.modelKey, Model: cfg.Model, Schema: h.schema}
	var placed []string
	if h.name == "pi" {
		for _, ext := range r.Layout.Extensions {
			dst := filepath.Join(h.root, "efiongs-fomo", filepath.Base(ext))
			if err := copyTree(filepath.Join(r.PackageDir, ext), dst); err != nil {
				return placed, prev, err
			}
			placed = append(placed, dst)
			change.Extension = dst
		}
	}
	if prev.Extension != "" && prev.Extension != change.Extension {
		change.DropExtension = prev.Extension
	}
	if cfg.Model == "" && prev.Model != "" {
		cur, err := agentsettings.Read(file, h.modelKey)
		switch {
		case err != nil:
			return placed, prev, err
		case cur == prev.Model:
			change.DropModel = true
		case cur != "":
			res.Notes = append(res.Notes, fmt.Sprintf("%s: the default model in %s is %s, not the %s this tool set, and no model is chosen now; left as it is", h.name, file, cur, prev.Model))
		}
	}
	if cfg.Model != "" {
		res.Entries = append(res.Entries, agentcheck.Entry{Harness: h.name, Model: cfg.Model})
		if m := projectModel(r.Project, h); m != "" {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: the project's own settings set model %s; the project's wins over the model set for the work user", h.name, m))
		}
	}
	now := setState{Model: cfg.Model, Extension: change.Extension}
	if change.Model == "" && change.Extension == "" && !change.DropModel && change.DropExtension == "" {
		return placed, now, nil
	}
	if err := agentsettings.Merge(file, change); err != nil {
		return placed, prev, err
	}
	return placed, now, nil
}

// Agent is one agent file of the package: its file name, its frontmatter name and its text.
type Agent struct{ File, Name, Text string }

// ReadAgents reads the agent files of the package's agent folders, in file order.
func ReadAgents(pkg string, l agentpkg.Layout) ([]Agent, error) {
	var agents []Agent
	for _, dir := range l.AgentDirs {
		files, err := filepath.Glob(filepath.Join(pkg, dir, "*.md"))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			name, err := agentrender.Name(string(data))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
			}
			agents = append(agents, Agent{filepath.Base(f), name, string(data)})
		}
	}
	return agents, nil
}

func projectHas(project string, dirs []string, file string) bool {
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(project, d, file)); err == nil {
			return true
		}
	}
	return false
}

// projectModel is the model the project's own settings choose for h, read only; a file that does not parse is no answer.
func projectModel(project string, h harness) string {
	for _, f := range h.projectConfig {
		if m, err := agentsettings.Read(filepath.Join(project, f), h.modelKey); err == nil && m != "" {
			return m
		}
	}
	return ""
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeFile(path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

// copyTree replaces dst with a copy of src (a folder or a file), keeping file modes.
func copyTree(src, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if e.IsDir() {
			if e.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return writeFile(target, data, info.Mode().Perm())
	})
}

func loadState(d Dirs) stateFile {
	var s stateFile
	if data, err := os.ReadFile(statePath(d)); err == nil && json.Unmarshal(data, &s) != nil {
		return stateFile{}
	}
	return s
}

func saveState(d Dirs, placed []string, settings map[string]setState) error {
	sort.Strings(placed)
	data, _ := json.MarshalIndent(stateFile{Paths: placed, Settings: settings}, "", "  ")
	return writeFile(statePath(d), append(data, '\n'), 0o644)
}

// removeStale removes what the last placing left and this one did not place. A recorded path outside the harness
// folders is never touched.
func removeStale(d Dirs, last, placed []string) ([]string, error) {
	now := map[string]bool{}
	for _, p := range placed {
		now[p] = true
	}
	var removed []string
	for _, p := range last {
		if now[p] || !insideHarness(d, p) {
			continue
		}
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return removed, err
		}
		removed = append(removed, p)
	}
	return removed, nil
}

func insideHarness(d Dirs, p string) bool {
	for _, root := range []string{d.Claude, d.Opencode, d.Pi} {
		if strings.HasPrefix(p, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
