package agentplace

import "path/filepath"

// Dirs are the work user's folders for each harness.
type Dirs struct {
	Home     string
	Claude   string // ~/.claude
	Opencode string // ~/.config/opencode
	Pi       string // ~/.pi/agent
}

// DefaultDirs are the harnesses' user folders under home; xdgConfig is $XDG_CONFIG_HOME, which OpenCode follows.
func DefaultDirs(home, xdgConfig string) Dirs {
	if xdgConfig == "" {
		xdgConfig = filepath.Join(home, ".config")
	}
	return Dirs{
		Home:     home,
		Claude:   filepath.Join(home, ".claude"),
		Opencode: filepath.Join(xdgConfig, "opencode"),
		Pi:       filepath.Join(home, ".pi", "agent"),
	}
}

// harness is where one harness keeps its settings, and in which key the default model goes.
type harness struct {
	name          string
	root          string
	settingsFile  string
	modelKey      string
	schema        string
	projectConfig []string // the project's own settings files that can set a model
}

func (d Dirs) harnesses() []harness {
	return []harness{
		{"claude", d.Claude, "settings.json", "model", "", []string{".claude/settings.json", ".claude/settings.local.json"}},
		{"opencode", d.Opencode, "opencode.json", "model", "https://opencode.ai/config.json", []string{"opencode.json", ".opencode/opencode.json"}},
		{"pi", d.Pi, "settings.json", "defaultModel", "", []string{".pi/settings.json"}},
	}
}
