package agentproject

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// pointer is one setting the project tracks so a harness finds .fomo. Only these are checked, never written. Claude
// Code needs none: it loads .fomo with --plugin-dir.
type pointer struct {
	file string // relative to the project's root
	path string // the setting, for the message
	want string // what it must hold, for the message
	ok   func(root map[string]any) bool
}

var pointers = []pointer{
	{"opencode.json", "skills", `"./.fomo/skills"`, listHas("./.fomo/skills", "skills")},
	{"opencode.json", "plugins", `"./.fomo/opencode/plugin"`, listHas("./.fomo/opencode/plugin", "plugins")},
	{".pi/settings.json", "skills", `"../.fomo/skills"`, listHas("../.fomo/skills", "skills")},
	{".pi/settings.json", "subagents.agentScanDirs", `".fomo/pi/agents"`, listHas(".fomo/pi/agents", "subagents", "agentScanDirs")},
	{".pi/settings.json", "extensions", `"../.fomo/skills/efiongs-fomo-linear/pi-extension/deny-paths.ts"`, listHas("../.fomo/skills/efiongs-fomo-linear/pi-extension/deny-paths.ts", "extensions")},
}

// staleSources are the settings files that may still register .fomo as a Claude Code plugin source, and the registration:
// it lands in the user's home, one fomo entry for every checkout, so a checkout without .fomo loads another's.
var staleSources = []string{".claude/settings.json", ".claude/settings.local.json"}

func staleSource(settings map[string]any) []string {
	var found []string
	if dig(settings, "extraKnownMarketplaces", "fomo") != nil {
		found = append(found, "extraKnownMarketplaces.fomo")
	}
	enabled, _ := dig(settings, "enabledPlugins").(map[string]any)
	if _, set := enabled["fomo@fomo"]; set {
		found = append(found, `enabledPlugins["fomo@fomo"]`)
	}
	return found
}

func dig(m map[string]any, keys ...string) any {
	var v any = m
	for _, k := range keys {
		next, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = next[k]
	}
	return v
}

// listHas is true when the setting at keys is a list holding want (the project may list more).
func listHas(want string, keys ...string) func(map[string]any) bool {
	return func(r map[string]any) bool {
		list, _ := dig(r, keys...).([]any)
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}
}

// Project folders, relative to the root, that a harness reads beside .fomo and that win over it (OpenCode and PI let
// the project's own definition shadow a package's of the same name). The agent places match the OpenCode plugin's.
var (
	skillFolders = []string{".opencode/skills", ".opencode/skill", ".claude/skills", ".agents/skills", ".pi/skills"}
	agentFolders = []string{".opencode/agents", ".opencode/agent", ".claude/agents", ".pi/agents"}
	configFiles  = []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json"}
)

// CheckProject returns the warning lines for a project: each pointer setting missing or holding the wrong value, a
// pointer file that is not valid JSON, and each project skill or agent named like one in .fomo. It writes nothing.
func CheckProject(root string) []string {
	var warns []string
	byFile := map[string][]pointer{}
	var files []string
	for _, p := range pointers {
		if byFile[p.file] == nil {
			files = append(files, p.file)
		}
		byFile[p.file] = append(byFile[p.file], p)
	}
	for _, file := range files {
		path, shown := filepath.Join(root, filepath.FromSlash(file)), file
		if _, err := os.Stat(path); file == "opencode.json" && err != nil {
			// OpenCode also reads opencode.jsonc.
			if _, err := os.Stat(path + "c"); err == nil {
				shown, path = file+"c", path+"c"
			}
		}
		settings, problem := readJSON(path)
		if problem != "" {
			warns = append(warns, fmt.Sprintf("warning: %s %s; its pointers to %s were not checked", shown, problem, Dir))
			continue
		}
		for _, p := range byFile[file] {
			if settings == nil || !p.ok(settings) {
				warns = append(warns, fmt.Sprintf("warning: %s: %s must hold %s so the harness finds %s", shown, p.path, p.want, Dir))
			}
		}
	}
	for _, file := range staleSources {
		settings, problem := readJSON(filepath.Join(root, filepath.FromSlash(file)))
		if problem != "" {
			warns = append(warns, fmt.Sprintf("warning: %s %s; it was not checked for a stale %s plugin source", file, problem, Dir))
		}
		for _, key := range staleSource(settings) {
			warns = append(warns, fmt.Sprintf("warning: %s: %s is the old Claude Code plugin source for %s; remove it, since it registers one fomo plugin in the user's home for every checkout (start Claude Code with --plugin-dir %s instead)", file, key, Dir, Dir))
		}
	}
	return append(warns, shadows(root)...)
}

// readJSON reads a settings file, comments allowed (OpenCode reads them in .json and .jsonc alike): nil with no
// problem when it does not exist.
func readJSON(path string) (map[string]any, string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, "could not be read (" + err.Error() + ")"
	}
	var v map[string]any
	if err := json.Unmarshal(stripJSONC(data), &v); err != nil || v == nil {
		return nil, "is not a valid JSON object"
	}
	return v, ""
}

func shadows(root string) []string {
	var warns []string
	skills := names(filepath.Join(root, Dir, "skills"), true)
	agents := names(filepath.Join(root, Dir, "agents"), false)
	for _, f := range skillFolders {
		for n := range names(filepath.Join(root, filepath.FromSlash(f)), true) {
			if skills[n] {
				warns = append(warns, fmt.Sprintf("warning: %s/%s has the name of the skill %s in %s; OpenCode and PI take the project's", f, n, n, Dir))
			}
		}
	}
	for _, f := range agentFolders {
		for n := range names(filepath.Join(root, filepath.FromSlash(f)), false) {
			if agents[n] {
				warns = append(warns, fmt.Sprintf("warning: %s/%s.md has the name of the agent %s in %s; OpenCode and PI take the project's", f, n, n, Dir))
			}
		}
	}
	for _, f := range configFiles {
		cfg, _ := readJSON(filepath.Join(root, filepath.FromSlash(f)))
		for _, key := range []string{"agents", "agent"} {
			table, _ := cfg[key].(map[string]any)
			for n := range table {
				if agents[n] {
					warns = append(warns, fmt.Sprintf("warning: %s %s.%s has the name of the agent %s in %s; OpenCode takes the project's", f, key, n, n, Dir))
				}
			}
		}
	}
	sort.Strings(warns)
	return warns
}

// names lists the skill folders (dirs) or the agent files (without .md) in dir, as a set.
func names(dir string, dirs bool) map[string]bool {
	set := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		switch {
		case dirs && e.IsDir():
			set[e.Name()] = true
		case !dirs && !e.IsDir() && strings.HasSuffix(e.Name(), ".md"):
			set[strings.TrimSuffix(e.Name(), ".md")] = true
		}
	}
	return set
}
