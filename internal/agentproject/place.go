// Package agentproject places the workflow package into a project's own .fomo folder: one skills tree every harness
// reads, agents rendered per harness with the models the project's factory.toml names, an OpenCode plugin that adds
// those agents, and a record. It writes nothing else in the project except the lock file .fomo.lock and entries in the git exclude file, and never
// the project's own .claude, .opencode or .pi. The new tree is built beside .fomo and swapped in whole, so a session
// never reads a partial one.
package agentproject

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentplace"
	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
)

const (
	// Dir is the folder the package is placed into, at the project's root.
	Dir = ".fomo"
	// LockFile is the install lock, beside Dir in the project's root; never inside it.
	LockFile   = ".fomo.lock"
	recordFile = "placed.json"
	mapSkill   = "efiongs-fomo-map"
)

//go:embed opencode_plugin.js
var openCodePlugin []byte

// Request is one placing.
type Request struct {
	Root    string // the project's root
	Package agentpkg.Package
	Layout  agentpkg.Layout
	Config  agentconf.Config
	Fold    bool // compare paths without case (Windows and macOS)
	// UserSettings says the orchestrator models are written into the work user's own settings by the caller, so no
	// note says they are not applied.
	UserSettings bool
	// Rename moves a folder; nil is os.Rename. A test gives one that refuses.
	Rename func(oldPath, newPath string) error
}

// Result is what happened. Notes and Warnings are lines for the user; Entries are the models chosen, for the model
// check.
type Result struct {
	Changed         bool // the tree was written (false: it was already as it should be)
	Skills, Agents  int
	Notes, Warnings []string
	Entries         []agentcheck.Entry
}

// refused is a swap the file system would not do; the old tree is as it was.
type refused struct{ err error }

func (e refused) Error() string {
	return fmt.Sprintf("%s could not be replaced, so it is kept as it was: %v", Dir, e.err)
}
func (e refused) Unwrap() error { return e.err }

// IsRefused tells a swap the file system refused (the old tree is intact) from any other placing error.
func IsRefused(err error) bool { var r refused; return errors.As(err, &r) }

func (r Request) rename(a, b string) error {
	if r.Rename != nil {
		return r.Rename(a, b)
	}
	return os.Rename(a, b)
}

// build is the tree to place, in memory.
func (r Request) build(res *Result) (tree, error) {
	t := tree{}
	skills := append([]string{}, r.Layout.Skills...)
	for _, name := range r.Config.Optional {
		skills = append(skills, "./skills/"+name)
	}
	var placed []string
	seen := map[string]bool{}
	for _, s := range skills {
		base := filepath.Base(s)
		if seen[base] {
			continue
		}
		seen[base] = true
		src := filepath.Join(r.Package.Dir, s)
		if info, err := os.Stat(src); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("the package has no skill %s", base)
		}
		if err := t.readTree(src, "skills/"+base); err != nil {
			return nil, err
		}
		placed = append(placed, base)
	}
	sort.Strings(placed)
	res.Skills = len(placed)
	agents, err := agentplace.ReadAgents(r.Package.Dir, r.Layout)
	if err != nil {
		return nil, err
	}
	res.Agents = len(agents)
	if err := r.addAgents(t, agents, res); err != nil {
		return nil, err
	}
	if err := r.addMarketplace(t, placed, agents); err != nil {
		return nil, err
	}
	t["opencode/plugin/index.js"] = file{data: openCodePlugin}
	r.noteModels(agents, res)
	return t, nil
}

func (r Request) addAgents(t tree, agents []agentplace.Agent, res *Result) error {
	launcher := ".fomo/skills/" + mapSkill + "/scripts/tools.py"
	absLauncher := filepath.ToSlash(filepath.Join(r.Root, Dir, "skills", mapSkill, "scripts", "tools.py"))
	var openCode []agentrender.OpenCodeAgent
	for _, a := range agents {
		for _, h := range []struct{ name, dir string }{{"claude", "agents"}, {"pi", "pi/agents"}} {
			model := r.Config.Harness[h.name].Models[a.Name]
			text, err := agentrender.Render(a.Text, agentrender.Options{Harness: h.name, Model: model})
			if err != nil {
				return fmt.Errorf("%s: %w", a.File, err)
			}
			t[h.dir+"/"+a.File] = file{data: []byte(text)}
			if model != "" {
				res.Entries = append(res.Entries, agentcheck.Entry{Harness: h.name, Agent: a.Name, Model: model})
			}
		}
		model := r.Config.Harness["opencode"].Models[a.Name]
		oa, err := agentrender.RenderOpenCode(a.Text, agentrender.Options{Model: model}, launcher, absLauncher)
		if err != nil {
			if model == "" {
				return fmt.Errorf("%s: %w", a.File, err)
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("warning: opencode: agent %s: %v; it keeps the harness's default model", a.Name, err))
			if oa, err = agentrender.RenderOpenCode(a.Text, agentrender.Options{}, launcher, absLauncher); err != nil {
				return fmt.Errorf("%s: %w", a.File, err)
			}
		} else if model != "" {
			res.Entries = append(res.Entries, agentcheck.Entry{Harness: "opencode", Agent: a.Name, Model: model})
		}
		openCode = append(openCode, oa)
	}
	data, err := json.MarshalIndent(map[string]any{"agents": openCode}, "", "  ")
	if err != nil {
		return err
	}
	t["opencode/agents.json"] = file{data: append(data, '\n')}
	return nil
}

// addMarketplace writes the Claude Code marketplace that lists the placed skills and agents as one plugin, loaded in
// place from .fomo.
func (r Request) addMarketplace(t tree, skills []string, agents []agentplace.Agent) error {
	var skillPaths, agentPaths []string
	for _, s := range skills {
		skillPaths = append(skillPaths, "./skills/"+s)
	}
	for _, a := range agents {
		agentPaths = append(agentPaths, "./agents/"+a.File)
	}
	data, err := json.MarshalIndent(map[string]any{
		"name":        "fomo",
		"owner":       map[string]string{"name": "efi0ng"},
		"description": "The Factory workflow package",
		"plugins": []map[string]any{{
			"name": "fomo", "source": "./", "strict": false,
			"description": "The Factory workflow: skills and agents that refine, orchestrate, build, review and land plans tracked in Linear.",
			"author":      map[string]string{"name": "efi0ng"},
			"skills":      skillPaths, "agents": agentPaths,
		}},
	}, "", "  ")
	t[".claude-plugin/marketplace.json"] = file{data: append(data, '\n')}
	return err
}

// noteModels names what the config chose that project mode cannot apply, or that matches nothing.
func (r Request) noteModels(agents []agentplace.Agent, res *Result) {
	known := map[string]bool{}
	for _, a := range agents {
		known[a.Name] = true
	}
	for _, h := range agentconf.Harnesses {
		c := r.Config.Harness[h]
		if c.Model != "" {
			res.Entries = append(res.Entries, agentcheck.Entry{Harness: h, Model: c.Model})
			if !r.UserSettings {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: the orchestrator model %s is not applied in project mode (it writes no settings; --user-settings writes it into the work user's own); start the session with %s --model %s", h, c.Model, h, c.Model))
			}
		}
		names := make([]string, 0, len(c.Models))
		for name := range c.Models {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !known[name] {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: models names agent %s, which the package does not have", h, name))
			}
		}
	}
}

// Recover puts .fomo back after a run that was killed in the middle of a swap. Hold the lock. The swap has two
// renames: .fomo to .fomo.old, then .fomo.new to .fomo. Killed between them, only .fomo.old holds a tree and it is
// moved back; killed after, .fomo.old is the leftover. A half-built .fomo.new is never kept.
func (r Request) Recover() error {
	fomo, old, staging := filepath.Join(r.Root, Dir), filepath.Join(r.Root, Dir+".old"), filepath.Join(r.Root, Dir+".new")
	if _, err := os.Lstat(fomo); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(old); err == nil {
			if err := r.rename(old, fomo); err != nil {
				return err
			}
		}
	}
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	return os.RemoveAll(staging)
}

// Place builds the tree and swaps it in when it differs from what is there. Hold the lock and call Recover first. On
// an error the previous .fomo is as it was.
func (r Request) Place() (Result, error) {
	var res Result
	t, err := r.build(&res)
	if err != nil {
		return res, err
	}
	record, err := t.record(r.Package.Ref, r.Package.Commit)
	if err != nil {
		return res, err
	}
	full := tree{}
	for p, f := range t {
		full[p] = f
	}
	full[recordFile] = file{data: record}
	fomo := filepath.Join(r.Root, Dir)
	if full.sameAsDisk(fomo, r.Fold) {
		return res, nil
	}
	res.Changed = true
	staging, old := filepath.Join(r.Root, Dir+".new"), filepath.Join(r.Root, Dir+".old")
	if err := full.write(staging); err != nil {
		os.RemoveAll(staging)
		return res, err
	}
	hadOld := true
	if _, err := os.Lstat(fomo); errors.Is(err, fs.ErrNotExist) {
		hadOld = false
	}
	if hadOld {
		if err := r.rename(fomo, old); err != nil {
			os.RemoveAll(staging)
			return res, refused{err}
		}
	}
	if err := r.rename(staging, fomo); err != nil {
		if hadOld {
			if back := r.rename(old, fomo); back != nil {
				return res, fmt.Errorf("%s could not be replaced (%w) and the old one could not be put back (%v); the next run restores it from %s", Dir, err, back, Dir+".old")
			}
		}
		os.RemoveAll(staging)
		return res, refused{err}
	}
	if err := os.RemoveAll(old); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("warning: %s.old could not be removed (%v); the next run does", Dir, err))
	}
	return res, nil
}
