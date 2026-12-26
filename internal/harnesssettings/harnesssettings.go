// Package harnesssettings writes the user settings of Claude Code and OpenCode on the machine it runs on, the same on a
// pod and in an account.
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
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// The keys the Factory writes, by file. A key not named here is never touched. Folders and instructions are replaced whole.
//
//	~/.claude.json:                 hasCompletedOnboarding, theme (only when none), projects.<clone>.{hasTrustDialogAccepted, hasCompletedProjectOnboarding} (also the Floor manager's place, when it exists)
//	~/.claude/settings.json:        permissions.additionalDirectories, env.DISABLE_AUTOUPDATER, permissions.deny (the Factory's entries only)
//	~/.config/opencode/opencode.json: autoupdate, model (when the first clone names one), instructions, permission.question, permission.external_directory,
//	                                permission.read and permission.edit (the Factory's entries only)
//
// The deny rules keep both harnesses' read and edit tools out of the Factory's secret folders (a backstop: a shell can still open
// them). The Factory adds its entries and never removes or changes one it did not write, so a person's own rules stay; a folder the
// base once had and no longer has keeps its entry, which harms nothing.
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
	// Machine finds the Factory's folders for this account.
	Machine machinedir.System
}

// System is Input for the machine this program runs on.
func System(home, temp string, clones []string) Input {
	getenv := os.Getenv
	if h, err := os.UserHomeDir(); err != nil || h != home {
		getenv = func(string) string { return "" } // another account's folders do not follow this process's environment
	}
	machine := machinedir.System{GOOS: runtime.GOOS, Getenv: getenv, Home: func() (string, error) { return home, nil }}
	return Input{Home: home, Temp: temp, Clones: clones, GOOS: runtime.GOOS, FoldCase: runtime.GOOS == "windows" || runtime.GOOS == "darwin", Machine: machine}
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
	denied, err := secretFolders(in)
	if err != nil {
		return nil, err
	}
	place := fmplace.Dir(in.Home)
	claude, claudeSettings := filepath.Join(in.Home, ".claude.json"), filepath.Join(in.Home, ".claude", "settings.json")
	opencode := opencodeFile(in)

	var plan []planned
	for _, f := range []struct {
		path  string
		apply func(object)
		order [][]string // paths of the maps whose key order is kept
	}{
		{claude, func(o object) { applyClaude(o, in.Clones, place, isDir(place)) }, nil},
		{claudeSettings, func(o object) { applyClaudeSettings(o, folders, denied) }, nil},
		{opencode, func(o object) { applyOpenCode(o, folders, denied, model, in.Clones[0]) }, [][]string{{"permission", "read"}, {"permission", "edit"}}},
	} {
		p, err := prepare(f.path, f.apply, f.order)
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

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// opencodeFile is OpenCode's settings file: under XDG_CONFIG_HOME when this process's own account sets it to an absolute folder
// (as the Factory's folders follow it), else under the home folder's .config.
func opencodeFile(in Input) string {
	if in.Machine.Getenv != nil {
		if x := in.Machine.Getenv("XDG_CONFIG_HOME"); in.Machine.IsAbs(x) {
			return filepath.Join(x, "opencode", "opencode.json")
		}
	}
	return filepath.Join(in.Home, ".config", "opencode", "opencode.json")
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
// The maps at the paths in order keep their key order, which is their meaning.
func prepare(path string, apply func(object), order [][]string) (planned, error) {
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
		for _, p := range order {
			keepOrder(data, current, p)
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
	case *rules:
		c := &rules{keys: slices.Clone(v.keys), vals: make(object, len(v.vals))}
		for k, x := range v.vals {
			c.vals[k] = clone(x)
		}
		return c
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

// applyClaude trusts every clone and, while it exists, the Floor manager's place (its first start gives no prompt); a place that is
// gone loses the trust settings gave it, though a person's own entry for it stays.
func applyClaude(o object, clones []string, place string, placeExists bool) {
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
	p, has := projects[filepath.ToSlash(filepath.Clean(place))].(object)
	switch {
	case placeExists:
		p = sub(projects, filepath.ToSlash(filepath.Clean(place)))
		p["hasTrustDialogAccepted"] = true
		p["hasCompletedProjectOnboarding"] = true
	case has:
		p["hasTrustDialogAccepted"] = false
	}
}

func applyClaudeSettings(o object, folders []string, denied []denial) {
	permissions := sub(o, "permissions")
	permissions["additionalDirectories"] = strings2any(folders)
	list, _ := permissions["deny"].([]any)
	for _, d := range denied {
		for _, tool := range []string{"Read", "Edit"} {
			if rule := tool + "(" + d.claude + ")"; !slices.Contains(list, any(rule)) {
				list = append(list, rule)
			}
		}
	}
	permissions["deny"] = list
	sub(o, "env")["DISABLE_AUTOUPDATER"] = "1" // the pinned version stays
}

func applyOpenCode(o object, folders []string, denied []denial, model, first string) {
	o["autoupdate"] = false
	if model != "" {
		o["model"] = model
	}
	o["instructions"] = []any{filepath.ToSlash(filepath.Join(first, NeedsYouFormat))}
	if list, ok := o["permissions"].([]any); ok {
		o["permissions"] = nativeRules(list, folders, denied) // the current field wins over the superseded one
		return
	}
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
	for _, tool := range []string{"read", "edit"} {
		var r *rules
		switch v := permission[tool].(type) {
		case *rules:
			r = v
		case string:
			r = newRules("*", v)
		default:
			r = newRules()
		}
		for _, d := range denied {
			r.last(d.opencode, "deny") // after the person's rules: the last match wins
		}
		permission[tool] = r
	}
}

// nativeRules is list with the Factory's rules after the person's own (the last matching rule wins), each added once.
func nativeRules(list []any, folders []string, denied []denial) []any {
	add := func(action, resource, effect string) {
		rule := object{"action": action, "resource": resource, "effect": effect}
		if !slices.ContainsFunc(list, func(x any) bool { return reflect.DeepEqual(x, rule) }) {
			list = append(list, rule)
		}
	}
	add("question", "*", "deny")
	for _, f := range folders {
		add("external_directory", f+"/**", "allow")
	}
	for _, action := range []string{"read", "edit"} {
		for _, d := range denied {
			add(action, d.opencode, "deny")
		}
	}
	return list
}

// rules is an OpenCode permission map that keeps its key order: the last matching rule wins, so the order is part of its meaning.
type rules struct {
	keys []string
	vals object
}

func newRules(pairs ...string) *rules {
	r := &rules{vals: object{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		r.keys, r.vals[pairs[i]] = append(r.keys, pairs[i]), pairs[i+1]
	}
	return r
}

// last makes key hold value as the last rule; a rule already there as such stays where it is.
func (r *rules) last(key, value string) {
	if r.vals[key] == value && slices.Contains(r.keys, key) {
		return
	}
	r.keys = append(slices.DeleteFunc(r.keys, func(k string) bool { return k == key }), key)
	r.vals[key] = value
}

func (r *rules) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, k := range r.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		key, err := encode(k)
		if err != nil {
			return nil, err
		}
		val, err := encode(r.vals[k])
		if err != nil {
			return nil, err
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(val)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimRight(out.Bytes(), "\n"), err
}

// keepOrder swaps the map at path in current for a rules that holds the keys in the order data has them.
func keepOrder(data []byte, current object, path []string) {
	parent := current
	raw := json.RawMessage(data)
	for _, k := range path[:len(path)-1] {
		next, ok := parent[k].(object)
		if !ok {
			return
		}
		parent = next
	}
	m, ok := parent[path[len(path)-1]].(object)
	if !ok {
		return
	}
	for _, k := range path {
		var level map[string]json.RawMessage
		if json.Unmarshal(raw, &level) != nil {
			return
		}
		raw = level[k]
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	r := &rules{vals: m}
	if _, err := dec.Token(); err != nil {
		return
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return
		}
		if k := key.(string); !slices.Contains(r.keys, k) {
			r.keys = append(r.keys, k)
		}
	}
	parent[path[len(path)-1]] = r
}

// denial is one folder the harnesses' read and edit tools are kept out of, as each harness anchors a path.
type denial struct{ claude, opencode string }

// secretFolders are the base's folders that hold secrets: settings and secrets, model logins, the CI box logins, a move's
// backups, the target accounts' keys, and the programs' state.
func secretFolders(in Input) ([]denial, error) {
	m := in.Machine
	var out []denial
	for _, f := range []func() (string, error){m.Secrets, m.Logins, m.CI, m.Backup, m.Keys, func() (string, error) { return m.State("") }} {
		dir, err := f()
		if err != nil {
			return nil, err
		}
		out = append(out, anchor(dir, in.Home))
	}
	return out, nil
}

// anchor writes dir/** the way each harness anchors it to the account. Under the home folder both use `~/`, which Claude Code
// already honours on Windows (`~/AppData/Local/...`). Elsewhere Claude Code needs `//` before the absolute path (a path with a
// single `/` is relative to the settings file), and Windows drives are written as `//c/...`; OpenCode takes the absolute path.
func anchor(dir, home string) denial {
	d, h := filepath.ToSlash(dir), strings.TrimSuffix(filepath.ToSlash(home), "/")
	if rest, ok := strings.CutPrefix(d, h+"/"); ok && h != "" {
		p := "~/" + rest + "/**"
		return denial{p, p}
	}
	if len(d) > 2 && d[1] == ':' { // a drive: Claude Code writes C:/x as //c/x
		return denial{"//" + strings.ToLower(d[:1]) + d[2:] + "/**", d + "/**"}
	}
	return denial{"/" + d + "/**", d + "/**"}
}
