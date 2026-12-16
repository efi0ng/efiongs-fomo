// Package pages publishes agent pages (.html, .md) to a project's pages repository and gives their links.
package pages

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
)

// SettingsName is the settings file, found from the current folder upward.
const SettingsName = "efiongs-fomo-pages.toml"

// Settings are the project's pages settings.
type Settings struct {
	Team       string
	Repository string
	Base       string // without a trailing slash
	Helper     string // git credential helper command with {checkout} filled; may be empty
	Root       string // the settings file's folder
}

func findSettings(start string) (string, error) {
	for dir := start; ; {
		path := filepath.Join(dir, SettingsName)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", notPublished("no %s in %s or above", SettingsName, start)
		}
		dir = parent
	}
}

// falsy is Python's truth test, which the settings file's helper has always been read by: 0, false and [] mean none.
func falsy(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map:
		return rv.Len() == 0
	case reflect.Bool:
		return !rv.Bool()
	case reflect.Int, reflect.Int64:
		return rv.Int() == 0
	case reflect.Float64:
		return rv.Float() == 0
	}
	return false
}

// Load reads the settings found from start upward.
func Load(start string) (*Settings, error) {
	start, err := filepath.Abs(start)
	if err != nil {
		return nil, notPublished("cannot read the current folder: %v", err)
	}
	if real, err := filepath.EvalSymlinks(start); err == nil {
		start = real
	}
	path, err := findSettings(start)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if _, err := toml.DecodeFile(path, &data); err != nil {
		return nil, notPublished("cannot read %s: %v", SettingsName, err)
	}
	var missing []string
	for _, k := range []string{"team", "repository", "base"} {
		if s, ok := data[k].(string); !ok || s == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return nil, notPublished("%s lacks %s", SettingsName, strings.Join(missing, ", "))
	}
	team := data["team"].(string)
	if !part.MatchString(team) {
		return nil, notPublished("%s: team is not a folder name", SettingsName)
	}
	root := filepath.Dir(path)
	helper := ""
	if raw := data["credential_helper"]; !falsy(raw) {
		h, ok := raw.(string)
		if !ok {
			return nil, notPublished("%s: credential_helper is not a command (text)", SettingsName)
		}
		if strings.Contains(h, "{python}") {
			return nil, notPublished("%s: credential_helper names {python}, which is no longer filled; name the command itself", SettingsName)
		}
		helper = strings.ReplaceAll(h, "{checkout}", shellQuote(filepath.ToSlash(root)))
	}
	return &Settings{
		Team:       team,
		Repository: data["repository"].(string),
		Base:       strings.TrimRight(data["base"].(string), "/"),
		Helper:     helper,
		Root:       root,
	}, nil
}

// shellQuote quotes as Python's shlex.quote does: git runs the helper through its own posix shell on every system.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !(r < 0x80 && (r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			strings.ContainsRune("@%+=:,./-", r))) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
