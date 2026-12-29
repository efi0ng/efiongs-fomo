// Package planconf reads the [plan] table of a project's factory.toml: the facts the plan tools need about the
// project (its folders, its per-place .env keys, the files a worktree gets, the commands a submit runs), and
// expands a command's placeholders. Nothing about any project is in the Factory; every name here comes from the table.
package planconf

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Plan is the [plan] table. Folders are relative to the main checkout (an absolute path is kept as written).
type Plan struct {
	// Worktrees holds one folder per plan: <worktrees>/<plan>. Required.
	Worktrees string `toml:"worktrees"`
	// Base is the branch a plan branches from and lands on, a local branch of the main checkout. Required.
	Base string `toml:"base"`
	// KeyTable and KeyClass name the file that classes the project's .env keys and the class whose keys stay in a
	// worktree's .env (a TOML file whose [keys] table maps a key to {class = "..."}). Both or neither; a project with
	// neither has no .env, and a worktree gets none.
	KeyTable string `toml:"key_table"`
	KeyClass string `toml:"key_class"`
	// Data and DataKey: each worktree's own data folder is <data>/<plan>, set as DataKey in its .env. Both or neither;
	// they need KeyTable.
	Data    string `toml:"data"`
	DataKey string `toml:"data_key"`
	// SettingsCheckout is the checkout whose .fomo-bin/fomo the credential helper runs and whose .env names the App's
	// settings; absent, the main checkout. `plan new --settings-from` overrides it.
	SettingsCheckout string `toml:"settings_checkout"`
	// Copy lists what a worktree gets from the main checkout.
	Copy []CopyFile `toml:"copy"`
	// Submit lists the commands `plan submit` runs in the worktree, in order, before it pushes.
	Submit []Command `toml:"submit"`
	// PR holds the project's lines of a PR description.
	PR PRBody `toml:"pr"`
}

// Command is one step of a submit: an argument list (no shell), each argument expanded by Expander, run in the
// worktree. The first nonzero exit stops the submit with that code.
type Command struct {
	Run []string `toml:"run"`
	// Draft replaces Run on a draft submit; SkipOnDraft leaves the step out of one. Both are optional, and not together.
	Draft       []string `toml:"draft"`
	SkipOnDraft bool     `toml:"skip_on_draft"`
}

// For is the argument list to run for a draft or a final submit, nil when the step is skipped.
func (c Command) For(draft bool) []string {
	switch {
	case !draft:
		return c.Run
	case c.SkipOnDraft:
		return nil
	case len(c.Draft) > 0:
		return c.Draft
	}
	return c.Run
}

// PRBody is the project's part of a PR description. Every key is optional.
type PRBody struct {
	// OpenedBy is the line after `Closes <KEY>-<n>`, as written.
	OpenedBy string `toml:"opened_by"`
	// DraftMarker ends the body of a draft submit and is removed by the next one; a project's landing may read it.
	DraftMarker string `toml:"draft_marker"`
	// CheckConfig lists the paths of the checks' own config: a file by its exact path, a folder by a trailing slash.
	// The branch's changes to them are named in the description for the reviewer; nothing reads that note.
	CheckConfig []string `toml:"check_config"`
}

// CopyFile is one file or folder copied from the main checkout to the same path in the worktree.
type CopyFile struct {
	Path     string   `toml:"path"`     // slash-separated, relative, inside the checkout
	OS       []string `toml:"os"`       // GOOS values it is copied for; empty is every system
	Required bool     `toml:"required"` // refuse `new` when it is missing (for the running system)
}

// Systems are the operating systems a CopyFile may name.
var Systems = []string{"windows", "darwin", "linux"}

// Load reads and checks the [plan] table of root's factory.toml. A refusal names the key it is about.
func Load(root string) (Plan, error) {
	plan, file, err := read(root)
	if err != nil {
		return Plan{}, err
	}
	if err := plan.validate(); err != nil {
		return Plan{}, fmt.Errorf("%s: %w", file, err)
	}
	return plan, nil
}

// LoadBase reads [plan] base alone, for a repository that runs no plan tool: no other key of the table is needed, and an
// unknown one is still refused.
func LoadBase(root string) (string, error) {
	plan, file, err := read(root)
	if err != nil {
		return "", err
	}
	if plan.Base == "" {
		return "", fmt.Errorf("%s: [plan] base is missing", file)
	}
	return plan.Base, nil
}

// read is the [plan] table as written, with the file's name.
func read(root string) (Plan, string, error) {
	file := filepath.Join(root, "factory.toml")
	var doc struct {
		Plan *Plan `toml:"plan"`
	}
	md, err := toml.DecodeFile(file, &doc)
	if err != nil {
		return Plan{}, "", fmt.Errorf("%s: %w", file, err)
	}
	if doc.Plan == nil {
		return Plan{}, "", fmt.Errorf("%s has no [plan] table", file)
	}
	for _, k := range md.Undecoded() {
		if len(k) > 0 && k[0] == "plan" {
			return Plan{}, "", fmt.Errorf("%s: [plan] has an unknown key %s", file, k)
		}
	}
	return *doc.Plan, file, nil
}

func (p Plan) validate() error {
	need := func(key, value string) error {
		if value == "" {
			return fmt.Errorf("[plan] %s is missing", key)
		}
		return nil
	}
	for _, c := range []error{need("worktrees", p.Worktrees), need("base", p.Base)} {
		if c != nil {
			return c
		}
	}
	if err := together("key_table", p.KeyTable, "key_class", p.KeyClass); err != nil {
		return err
	}
	if err := together("data", p.Data, "data_key", p.DataKey); err != nil {
		return err
	}
	if p.DataKey != "" && p.KeyTable == "" {
		return fmt.Errorf("[plan] data_key needs key_table and key_class")
	}
	if p.KeyTable != "" {
		if err := inside("key_table", p.KeyTable); err != nil {
			return err
		}
	}
	for i, c := range p.Submit {
		if len(c.Run) == 0 || c.Run[0] == "" {
			return fmt.Errorf("[plan] submit[%d].run is missing", i)
		}
		if c.SkipOnDraft && len(c.Draft) > 0 {
			return fmt.Errorf("[plan] submit[%d] has both draft and skip_on_draft", i)
		}
	}
	for i, c := range p.Copy {
		if err := inside(fmt.Sprintf("copy[%d].path", i), c.Path); err != nil {
			return err
		}
		for _, name := range c.OS {
			if !slices.Contains(Systems, name) {
				return fmt.Errorf("[plan] copy[%d].os: %q is not one of %s", i, name, strings.Join(Systems, ", "))
			}
		}
	}
	return nil
}

// inside refuses an empty, absolute or escaping path.
func inside(key, path string) error {
	if path == "" {
		return fmt.Errorf("[plan] %s is missing", key)
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	if filepath.IsAbs(filepath.FromSlash(path)) || strings.HasPrefix(path, "/") || clean == ".." || strings.HasPrefix(clean, "../") || clean == "." {
		return fmt.Errorf("[plan] %s %q must be a path inside the checkout", key, path)
	}
	return nil
}

// Under is dir resolved against root: relative to it, or as written when absolute.
func Under(root, dir string) string {
	dir = filepath.FromSlash(dir)
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(root, dir)
}

// KeyClasses reads the key table of the project at root: each key's class.
func (p Plan) KeyClasses(root string) (map[string]string, error) {
	if p.KeyTable == "" {
		return nil, nil
	}
	file := filepath.Join(root, filepath.FromSlash(p.KeyTable))
	var doc struct {
		Keys map[string]struct {
			Class string `toml:"class"`
		} `toml:"keys"`
	}
	if _, err := toml.DecodeFile(file, &doc); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("[plan] key_table: %s is missing", file)
		}
		return nil, fmt.Errorf("[plan] key_table: %s: %w", file, err)
	}
	if len(doc.Keys) == 0 {
		return nil, fmt.Errorf("[plan] key_table: %s has no [keys] table", file)
	}
	classes := make(map[string]string, len(doc.Keys))
	for name, k := range doc.Keys {
		classes[name] = k.Class
	}
	return classes, nil
}

// Expander turns the placeholders of a command into values. Vars are the fixed names ("plan", "branch", "target",
// "worktree"). A key name (upper case) is read from Env, the worktree's .env, and only when its class in Classes is
// KeyClass: a secret is never expanded.
type Expander struct {
	Vars     map[string]string
	Env      map[string]string
	Classes  map[string]string
	KeyClass string
}

// Expand replaces each {name} of text; "{{" and "}}" stand for the braces themselves. A refusal names the placeholder.
func (e Expander) Expand(text string) (string, error) {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '{' && strings.HasPrefix(text[i:], "{{"):
			out.WriteByte('{')
			i++
		case c == '}' && strings.HasPrefix(text[i:], "}}"):
			out.WriteByte('}')
			i++
		case c == '{':
			end := strings.IndexByte(text[i:], '}')
			if end < 0 {
				return "", fmt.Errorf("%q: a { has no closing }", text)
			}
			value, err := e.lookup(text[i+1 : i+end])
			if err != nil {
				return "", err
			}
			out.WriteString(value)
			i += end
		case c == '}':
			return "", fmt.Errorf("%q: a } has no opening {", text)
		default:
			out.WriteByte(c)
		}
	}
	return out.String(), nil
}

func (e Expander) lookup(name string) (string, error) {
	if v, ok := e.Vars[name]; ok {
		return v, nil
	}
	if name == "" || name != strings.ToUpper(name) {
		return "", fmt.Errorf("placeholder {%s} is unknown", name)
	}
	class, known := e.Classes[name]
	switch {
	case !known:
		return "", fmt.Errorf("placeholder {%s} is not a key of the key table", name)
	case class != e.KeyClass:
		return "", fmt.Errorf("placeholder {%s} is refused: its class is %q, only %q keys are expanded", name, class, e.KeyClass)
	}
	v, ok := e.Env[name]
	if !ok {
		return "", fmt.Errorf("placeholder {%s} is not set in the worktree's .env", name)
	}
	return v, nil
}

// together refuses one of two keys given without the other.
func together(a, av, b, bv string) error {
	switch {
	case av == "" && bv != "":
		return fmt.Errorf("[plan] %s needs %s, which is missing", b, a)
	case av != "" && bv == "":
		return fmt.Errorf("[plan] %s needs %s, which is missing", a, b)
	}
	return nil
}
