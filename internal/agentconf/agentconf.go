// Package agentconf reads the [agents] table of a project's factory.toml: which workflow package release to place
// and which model each harness and each of its agents uses. Everything is optional; a name it does not give gets the
// package's own default. Other tables and keys of the file are not this package's and are ignored.
package agentconf

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Harnesses are the agent programs the package is placed for, in the order the tool reports them.
var Harnesses = []string{"claude", "opencode"}

// TagRe is the only form of a package release: vMAJOR.MINOR.PATCH.
var TagRe = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

var skillNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Require is the release the file asks for; Parse has already checked it.
func (c Config) Require() Requirement {
	r, _ := ParseRequirement(c.Package)
	return r
}

// Harness is the choice for one harness. Model is the orchestrator's, the harness's default model; Models maps an
// agent name to its model.
type Harness struct {
	Model  string            `toml:"model"`
	Models map[string]string `toml:"models"`
}

// BuiltinAgents are the agents a harness ships, which its `models` table may name besides the package's agents. Only
// those the placed plugin can set a model on are here. OpenCode 2.4.5 (`opencode debug agents`): the primary agents
// build and plan take the orchestrator model; compaction, summary and title are hidden; explore and general are the
// subagents. Claude Code is not set through a plugin, so they have none.
var BuiltinAgents = map[string][]string{"opencode": {"explore", "general"}}

// Config is the [agents] table. Package is a version requirement (see Requirement), or empty for the latest release;
// Optional names package skills outside the package's own list that project mode places too.
type Config struct {
	Package string
	// Origin is empty while Package is the project's own; a Factory host's choice (see Host) is replaced into Package
	// and Origin says where it came from, for the line install prints and the errors it raises.
	Origin   string
	Optional []string
	// Harnesses are the harnesses the project supports; empty means all of them. A harness outside the list is placed with
	// the package's defaults: its [agents.<harness>] choices are dropped.
	Harnesses []string
	Harness   map[string]Harness
	// Warnings are lines for the user about what Parse accepted and dropped: a leftover PI setting.
	Warnings []string
}

type file struct {
	Agents struct {
		Package   toml.Primitive `toml:"package"` // read as text only when the project's own package is read: on a Factory host its type does not matter
		Optional  []string       `toml:"optional"`
		Harnesses []string       `toml:"harnesses"`
		Claude    Harness        `toml:"claude"`
		Opencode  Harness        `toml:"opencode"`
		Pi        toml.Primitive `toml:"pi"` // the retired table: only its presence is read
	} `toml:"agents"`
}

// Parse reads the text of a factory.toml. A key inside [agents] it does not know is an error naming the key.
func Parse(text string) (Config, error) { return parse(text, true) }

// ParseForHost is Parse for a Factory host, whose package release is the host's choice and never the project's: the
// project's agents.package is not read at all, so a value a release cannot meet does not stop the Factory's tooling. Every
// other key is held to the same rules.
func ParseForHost(text string) (Config, error) { return parse(text, false) }

func parse(text string, readPackage bool) (Config, error) {
	var f file
	meta, err := toml.Decode(text, &f)
	if err != nil {
		return Config{}, fmt.Errorf("factory.toml: %w", err)
	}
	for _, key := range meta.Undecoded() {
		if len(key) > 0 && key[0] == "agents" && (len(key) < 2 || key[1] != "pi") { // the retired table's contents are not read
			return Config{}, fmt.Errorf("factory.toml: unknown key %q", key.String())
		}
	}
	a := f.Agents
	pkg := ""
	if readPackage && meta.IsDefined("agents", "package") {
		if err := meta.PrimitiveDecode(a.Package, &pkg); err != nil {
			return Config{}, fmt.Errorf("factory.toml: agents.package: %w", err)
		}
	}
	if _, err := ParseRequirement(pkg); err != nil {
		return Config{}, fmt.Errorf("factory.toml: agents.package %w", err)
	}
	for _, name := range a.Optional {
		if !skillNameRe.MatchString(name) {
			return Config{}, fmt.Errorf("factory.toml: agents.optional names %q, which is not a skill folder name", name)
		}
	}
	var warnings []string
	if meta.IsDefined("agents", "pi") {
		warnings = append(warnings, "warning: factory.toml: [agents.pi] is ignored (no tool runs PI); remove the table")
	}
	harnesses := a.Harnesses[:0:0]
	warnedPi := false
	for _, h := range a.Harnesses {
		if h == "pi" {
			if !warnedPi {
				warnings = append(warnings, `warning: factory.toml: agents.harnesses names "pi", which is ignored (no tool runs PI); remove it`)
				warnedPi = true
			}
			continue
		}
		harnesses = append(harnesses, h)
		if !slices.Contains(Harnesses, h) {
			return Config{}, fmt.Errorf("factory.toml: agents.harnesses names %q, which is not one of %s", h, strings.Join(Harnesses, ", "))
		}
	}
	cfg := Config{Package: pkg, Optional: a.Optional, Harnesses: harnesses, Harness: map[string]Harness{"claude": a.Claude, "opencode": a.Opencode}, Warnings: warnings}
	if len(harnesses) > 0 {
		for _, h := range Harnesses {
			c := cfg.Harness[h]
			if !slices.Contains(harnesses, h) && (c.Model != "" || len(c.Models) > 0) {
				cfg.Harness[h] = Harness{}
			}
		}
	}
	return cfg, nil
}

// Find returns the path of the factory.toml to read: path when given, else the nearest one from dir upward.
func Find(path, dir string) (string, error) {
	if path != "" {
		return path, nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "factory.toml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no factory.toml found from %s upward; give --config", strings.TrimSpace(dir))
		}
		dir = parent
	}
}

// Load reads and parses the file at path.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return Parse(string(data))
}

// LoadForHost is Load for a Factory host (see ParseForHost).
func LoadForHost(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return ParseForHost(string(data))
}
