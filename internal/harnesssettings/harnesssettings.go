// Package harnesssettings writes the user settings of Claude Code and OpenCode on the machine it runs on, the same on a
// pod and in an account. PI gets nothing.
//
// The Factory owns a short list of keys (the *Keys variables); every other key a harness or a person wrote stays. The allowed
// folders are one list for both harnesses, so a folder that drops out of it goes from both files. No key is ever written
// that would replace a login (apiKey): the logins are pushed.
package harnesssettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/accounthooks"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// The keys the Factory writes, by file. A key not named here is never touched. Folders and instructions are replaced whole.
//
//	~/.claude.json:                 hasCompletedOnboarding, theme (only when none), projects.<clone>.{hasTrustDialogAccepted, hasCompletedProjectOnboarding}
//	~/.claude/settings.json:        permissions.additionalDirectories, env.DISABLE_AUTOUPDATER
//	~/.config/opencode/opencode.json: autoupdate, model (when the first clone names one), instructions, permission.question, permission.external_directory
const (
	// NeedsYouFormat is where, in a clone, the format an agent asks the owner in is kept; OpenCode reads it as an instruction.
	NeedsYouFormat = ".fomo/skills/efiongs-fomo-linear/references/needs-you-format.md"
	// Disposable is the folder in the temp folder where test data and trials live.
	Disposable = "efiongs-fomo"
)

// Input is what the settings are made from.
type Input struct {
	Home string // the account's home folder
	Temp string // the system's temp folder
	// Clones is every clone on the machine, the first clone first: a clone not given loses its folders and its trust.
	Clones []string
	GOOS   string // runtime.GOOS spelling: which of a product's folder lists is used
	// FoldCase compares paths without case (Windows, macOS).
	FoldCase bool
}

// System is Input for the machine this program runs on.
func System(home, temp string, clones []string) Input {
	return Input{Home: home, Temp: temp, Clones: clones, GOOS: runtime.GOOS, FoldCase: runtime.GOOS == "windows" || runtime.GOOS == "darwin"}
}

type object = map[string]any

// Write makes the three files hold what in asks for and returns the paths it changed. Every file is read and checked first: a file
// that is not a JSON object, or a folder that is the home folder or holds it, is an error and nothing is written. A file that
// already says what it should is not touched.
func Write(in Input) ([]string, error) {
	if len(in.Clones) == 0 {
		return nil, errors.New("no clone is given")
	}
	folders, model, err := gather(in)
	if err != nil {
		return nil, err
	}
	claude, claudeSettings := filepath.Join(in.Home, ".claude.json"), filepath.Join(in.Home, ".claude", "settings.json")
	opencode := filepath.Join(in.Home, ".config", "opencode", "opencode.json")

	var plan []planned
	for _, f := range []struct {
		path  string
		apply func(object)
	}{
		{claude, func(o object) { applyClaude(o, in.Clones) }},
		{claudeSettings, func(o object) { applyClaudeSettings(o, folders) }},
		{opencode, func(o object) { applyOpenCode(o, folders, model, in.Clones[0]) }},
	} {
		p, err := prepare(f.path, f.apply)
		if err != nil {
			return nil, err
		}
		plan = append(plan, p)
	}
	var changed []string
	for _, p := range plan {
		if !p.differs {
			continue
		}
		if err := privatefile.Write(p.path, p.data); err != nil {
			return changed, err
		}
		changed = append(changed, p.path)
	}
	return changed, nil
}

// gather reads each clone's factory.toml: the allowed folders and the first clone's OpenCode model without its level.
func gather(in Input) (folders []string, model string, err error) {
	home := resolve(in.Home)
	add := func(source, folder string) error {
		if !filepath.IsAbs(folder) {
			return fmt.Errorf("%s: %q is not an absolute path", source, folder)
		}
		if holds(folder, home, in.FoldCase) {
			return fmt.Errorf("%s: %q is the home folder or holds it: it holds the logins", source, folder)
		}
		if s := filepath.ToSlash(filepath.Clean(folder)); !slices.Contains(folders, s) {
			folders = append(folders, s)
		}
		return nil
	}
	for i, clone := range in.Clones {
		if !filepath.IsAbs(clone) {
			return nil, "", fmt.Errorf("clone %q is not an absolute path", clone)
		}
		path := filepath.Join(clone, "factory.toml")
		if err := add("the parent of "+clone, filepath.Dir(clone)); err != nil {
			return nil, "", err
		}
		hooks, err := accounthooks.Read(path)
		if err != nil {
			return nil, "", err
		}
		for _, f := range hooks.Folders.For(in.GOOS) {
			if err := add(path+" [account] folders", f); err != nil {
				return nil, "", err
			}
		}
		if i == 0 {
			cfg, err := agentconf.Load(path)
			if err != nil {
				return nil, "", err
			}
			model, _, _ = strings.Cut(cfg.Harness["opencode"].Model, ":")
		}
	}
	if err := add("the temp folder", filepath.Join(in.Temp, Disposable)); err != nil {
		return nil, "", err
	}
	return folders, model, nil
}

// resolve is p with its symbolic links followed as far as it exists, so a link cannot hide the home folder.
func resolve(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return filepath.Join(p, rest)
		}
		rest, p = filepath.Join(filepath.Base(p), rest), parent
	}
}

// holds is whether folder is home or a folder above it.
func holds(folder, home string, foldCase bool) bool {
	folder = resolve(folder)
	if foldCase {
		folder, home = strings.ToLower(folder), strings.ToLower(home)
	}
	rel, err := filepath.Rel(folder, home)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type planned struct {
	path    string
	data    []byte
	differs bool
}

// prepare reads path (a missing file is an empty object), lays the Factory's keys over it and says whether that changes it.
func prepare(path string, apply func(object)) (planned, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return planned{}, fmt.Errorf("%s: cannot be read; left as it is", path)
	}
	current, exists := object{}, err == nil
	if exists {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()           // a number a harness wrote comes back as it was
		var extra json.RawMessage // data after the object (`{}]`) is not one JSON object either
		if err := dec.Decode(&current); err != nil || current == nil || dec.Decode(&extra) != io.EOF {
			return planned{}, fmt.Errorf("%s: not a JSON object; left as it is", path)
		}
	}
	next := clone(current).(object)
	apply(next)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(next); err != nil {
		return planned{}, fmt.Errorf("%s: %w", path, err)
	}
	return planned{path, out.Bytes(), !exists || !reflect.DeepEqual(current, next)}, nil
}

func clone(v any) any {
	switch v := v.(type) {
	case object:
		c := make(object, len(v))
		for k, x := range v {
			c[k] = clone(x)
		}
		return c
	case []any:
		c := make([]any, len(v))
		for i, x := range v {
			c[i] = clone(x)
		}
		return c
	}
	return v
}

// sub is the object at o[key], made when it is missing or not an object (a key the Factory owns below it).
func sub(o object, key string) object {
	if s, ok := o[key].(object); ok {
		return s
	}
	s := object{}
	o[key] = s
	return s
}

func strings2any(s []string) []any {
	out := make([]any, len(s))
	for i, x := range s {
		out[i] = x
	}
	return out
}

func applyClaude(o object, clones []string) {
	o["hasCompletedOnboarding"] = true
	if _, ok := o["theme"]; !ok {
		o["theme"] = "dark"
	}
	projects := sub(o, "projects")
	for _, c := range clones {
		p := sub(projects, filepath.ToSlash(filepath.Clean(c)))
		p["hasTrustDialogAccepted"] = true
		p["hasCompletedProjectOnboarding"] = true
	}
}

func applyClaudeSettings(o object, folders []string) {
	sub(o, "permissions")["additionalDirectories"] = strings2any(folders)
	sub(o, "env")["DISABLE_AUTOUPDATER"] = "1" // the pinned version stays
}

func applyOpenCode(o object, folders []string, model, first string) {
	o["autoupdate"] = false
	if model != "" {
		o["model"] = model
	}
	o["instructions"] = []any{filepath.ToSlash(filepath.Join(first, NeedsYouFormat))}
	if scalar, ok := o["permission"].(string); ok {
		o["permission"] = object{"*": scalar} // the owner's blanket rule stays, as the wildcard beside the Factory's
	}
	permission := sub(o, "permission")
	permission["question"] = "deny" // nobody is there to answer: a question ends the message in the needs-you format
	allowed := object{}
	for _, f := range folders {
		allowed[f+"/**"] = "allow"
	}
	permission["external_directory"] = allowed
}
