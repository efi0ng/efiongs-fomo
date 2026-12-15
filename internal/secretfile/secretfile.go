// Package secretfile reads key values from dotenv-style secrets files, by path, at each use.
//
// The format is the subset the project's other readers accept: KEY=VALUE per line, blank lines, "#" comment lines,
// a trailing " #" comment on a bare value, one pair of matching quotes round a value. No export, no interpolation,
// no escapes, no multi-line value. Lines end at CR, CRLF or LF only. A line outside the subset is refused by its
// number, never its text (a line may be a secret).
package secretfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	linePattern    = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$`)
	quotedPattern  = regexp.MustCompile(`^(?:"([^"]*)"|'([^']*)')\s*(?:#.*)?$`)
	commentPattern = regexp.MustCompile(`\s#`)
	variable       = regexp.MustCompile(`%([^%]+)%`)
)

// Parse returns the pairs of text; source names the file in a refusal.
func Parse(text, source string) (map[string]string, error) {
	values := map[string]string{}
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := linePattern.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s, line %d: not KEY=VALUE (the line is not shown)", source, i+1)
		}
		value, ok := parseValue(m[2])
		if !ok {
			return nil, fmt.Errorf("%s, line %d: not KEY=VALUE (the line is not shown)", source, i+1)
		}
		values[m[1]] = value
	}
	return values, nil
}

func parseValue(rest string) (string, bool) {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, `"`) || strings.HasPrefix(rest, "'") {
		m := quotedPattern.FindStringSubmatch(rest)
		if m == nil {
			return "", false
		}
		if strings.HasPrefix(rest, `"`) {
			return m[1], true
		}
		return m[2], true
	}
	if loc := commentPattern.FindStringIndex(rest); loc != nil {
		rest = rest[:loc[0]]
	}
	return strings.TrimSpace(rest), true
}

// Paths lists the files a pointer names: ";" separated, %NAME% (case-insensitive lookup in
// environ, left as written when unset) and a leading "~" expanded, empty parts dropped.
func Paths(pointer string, environ []string, home string) []string {
	names := map[string]string{}
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && name != "" {
			names[strings.ToUpper(name)] = value
		}
	}
	var out []string
	for _, part := range strings.Split(pointer, ";") {
		part = variable.ReplaceAllStringFunc(strings.TrimSpace(part), func(m string) string {
			if v, ok := names[strings.ToUpper(m[1:len(m)-1])]; ok {
				return v
			}
			return m
		})
		if part == "" {
			continue
		}
		if part == "~" || strings.HasPrefix(part, "~/") || strings.HasPrefix(part, `~\`) {
			part = home + part[1:]
		}
		out = append(out, part)
	}
	return out
}

// Load merges the files in order, a later file winning. A file that is not there adds no keys.
func Load(paths []string) (map[string]string, error) {
	merged := map[string]string{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, errors.Unwrap(err))
		}
		values, err := Parse(string(data), p)
		if err != nil {
			return nil, err
		}
		for k, v := range values {
			merged[k] = v
		}
	}
	return merged, nil
}

// Lookup finds a named value in the process environment, else in the files SECRETS_FILES names. That pointer is read
// from the environment, else from the .env of checkout (a file that is not there adds nothing). The returned function
// gives "" for a name that is nowhere; a refusal names a file and a line, never a value.
func Lookup(checkout string, environ []string, home string) (func(name string) string, error) {
	env := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env[k] = v
		}
	}
	pointer, ok := env["SECRETS_FILES"]
	if !ok {
		own := filepath.Join(checkout, ".env")
		data, err := os.ReadFile(own)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", own, errors.Unwrap(err))
		}
		values, err := Parse(string(data), own)
		if err != nil {
			return nil, err
		}
		pointer = values["SECRETS_FILES"]
	}
	merged, err := Load(Paths(pointer, environ, home))
	if err != nil {
		return nil, err
	}
	return func(name string) string {
		if v := env[name]; v != "" {
			return v
		}
		return merged[name]
	}, nil
}
