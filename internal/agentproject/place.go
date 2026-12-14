// Package agentproject places the workflow package into a project's own .fomo folder: one skills tree every harness
// reads, agents rendered per harness with the models the project's factory.toml names, a Claude Code plugin manifest,
// an OpenCode plugin that adds those agents, and a record. It writes nothing else in the project except the lock file .fomo.lock and entries in the git exclude file, and never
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
	"slices"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentcheck"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
)

const (
	// Dir is the folder the package is placed into, at the project's root.
	Dir = ".fomo"
	// LockFile is the install lock, beside Dir in the project's root; never inside it.
	LockFile   = ".fomo.lock"
	recordFile = "placed.json"
	// LayoutVersion numbers the shape of the placed tree (which files, and what they say). Raise it when a release of
	// fomo-agents places a tree an older one cannot be used as: a tree with a lower number is placed again.
	// 1: plugin.json in place of marketplace.json.
	// 2: agents.json carries primary_model, which the OpenCode plugin sets on build and plan.
	// 3: PI's agents name the provider of PI's OpenAI login (Request.PIModel).
	LayoutVersion = 3
	mapSkill      = "efiongs-fomo-map"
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
	// Rename moves a folder; nil is os.Rename. A test gives one that refuses.
	Rename func(oldPath, newPath string) error
	// PIModel turns a model of factory.toml into the name this machine's PI takes (agentcheck.PIModel); nil keeps it.
	PIModel func(model string) string
}

// model is the model harness is given for one chosen in factory.toml.
func (r Request) model(harness, model string) string {
	if harness == "pi" && model != "" && r.PIModel != nil {
		return r.PIModel(model)
	}
	return model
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
	agents, err := ReadAgents(r.Package.Dir, r.Layout)
	if err != nil {
		return nil, err
	}
	res.Agents = len(agents)
	if err := r.addAgents(t, agents, res); err != nil {
		return nil, err
	}
	addPlugin(t)
	t["opencode/plugin/index.js"] = file{data: openCodePlugin}
	r.noteModels(agents, res)
	return t, nil
}

func (r Request) addAgents(t tree, agents []Agent, res *Result) error {
	launcher := ".fomo/skills/" + mapSkill + "/scripts/tools.py"
	absLauncher := filepath.ToSlash(filepath.Join(r.Root, Dir, "skills", mapSkill, "scripts", "tools.py"))
	var openCode []agentrender.OpenCodeAgent
	for _, a := range agents {
		for _, h := range []struct{ name, dir string }{{"claude", "agents"}, {"pi", "pi/agents"}} {
			model := r.model(h.name, r.Config.Harness[h.name].Models[a.Name])
			text, err := agentrender.Render(a.Text, agentrender.Options{Model: model})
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
	// The orchestrator model goes to OpenCode's two primary agents by the plugin: its root command takes no --model, and
	// setting OpenCode's own default model would push subagents with no model of their own onto it.
	doc := struct {
		Primary *agentrender.OpenCodeModel  `json:"primary_model,omitempty"`
		Builtin []openCodeBuiltin           `json:"builtin_agents,omitempty"`
		Agents  []agentrender.OpenCodeAgent `json:"agents"`
	}{Agents: openCode}
	for _, id := range agentconf.BuiltinAgents["opencode"] {
		model := r.Config.Harness["opencode"].Models[id]
		if model == "" {
			continue
		}
		if m, err := agentrender.ParseOpenCodeModel(model); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("warning: opencode: agent %s: %v; it keeps the harness's default model", id, err))
		} else {
			doc.Builtin = append(doc.Builtin, openCodeBuiltin{ID: id, Model: m})
			res.Entries = append(res.Entries, agentcheck.Entry{Harness: "opencode", Agent: id, Model: model})
		}
	}
	if model := r.Config.Harness["opencode"].Model; model != "" {
		if m, err := agentrender.ParseOpenCodeModel(model); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("warning: opencode: the orchestrator %v; build and plan keep the harness's default model", err))
		} else {
			doc.Primary = &m
		}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	t["opencode/agents.json"] = file{data: append(data, '\n')}
	return nil
}

// openCodeBuiltin is a model for one of OpenCode's own agents, which the plugin sets.
type openCodeBuiltin struct {
	ID    string                    `json:"id"`
	Model agentrender.OpenCodeModel `json:"model"`
}

// addPlugin writes the Claude Code plugin manifest, so `claude --plugin-dir .fomo` loads the placed skills and agents
// as fomo:<name> and registers nothing in the Claude Code home. Its folders hold them by Claude Code's own layout.
func addPlugin(t tree) {
	t[".claude-plugin/plugin.json"] = file{data: []byte("{\n  \"name\": \"fomo\"\n}\n")}
}

// noteModels records the orchestrator models for the model check, and names each agent model that matches no agent of
// the package. The orchestrator model reaches a harness through `fomo-agents run`; nothing here writes it anywhere.
func (r Request) noteModels(agents []Agent, res *Result) {
	known := map[string]bool{}
	for _, a := range agents {
		known[a.Name] = true
	}
	for _, h := range agentconf.Harnesses {
		c := r.Config.Harness[h]
		builtin := agentconf.BuiltinAgents[h]
		if c.Model != "" {
			res.Entries = append(res.Entries, agentcheck.Entry{Harness: h, Model: r.model(h, c.Model)})
		}
		names := make([]string, 0, len(c.Models))
		for name := range c.Models {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !known[name] && !slices.Contains(builtin, name) {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: models names agent %s, which neither the package nor %s has (its built-in agents that take a model: %s)", h, name, h, strings.Join(builtin, ", ")))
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
	record, err := t.record(r.Package.Ref, r.Package.Commit, ConfigHash(r.Config))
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
