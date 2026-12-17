// Package secretfiles makes the files a pod is given from the project's [[secret_files]]: an environment variable's text,
// or the lines of local files (filtered, renamed, set, several merged into one pod file), after the never-send list has
// been held to them. It runs before a pod is rented, and what it says (notes, errors) names files and keys, never a value.
package secretfiles

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// File is the text of a file on the pod.
type File struct{ Path, Text string }

// sent is one value on its way to a pod file, with where it came from, for the never-send check.
type sent struct {
	entry int    // the index of the secret_files entry
	key   string // the pod file's key it becomes; empty for a whole-text source
	value string
}

// Build makes the pod's files in the order the entries name them, and the lines it has to say (what it skipped). getenv
// is the caller's environment.
func Build(c config.Config, getenv func(string) string) ([]File, []string, error) {
	var (
		files  []File
		notes  []string
		values []sent
		keys   = map[string]map[string]int{} // pod file -> key -> entry that gave it
		shared = map[string]int{}
		texts  = map[string][]string{}
		order  []string
	)
	for _, sf := range c.SecretFiles {
		shared[sf.File]++
	}
	for i, sf := range c.SecretFiles {
		var lines []line
		switch {
		case sf.Env != "":
			text := getenv(sf.Env)
			if text == "" {
				return nil, nil, fmt.Errorf("%s must be set", sf.Env)
			}
			values = append(values, sent{i, "", text})
			for _, l := range parse(text) {
				values = append(values, sent{i, l.Key, value(l.Raw)})
			}
			add(&order, texts, sf.File, text)
			continue
		case sf.Path != "":
			local, err := c.LocalPath(sf.Path)
			if err != nil {
				return nil, nil, fmt.Errorf("secret_files[%d]: path %w", i, err)
			}
			if bad := refusedName(c, sf.Path, local); bad != "" {
				return nil, nil, fmt.Errorf("secret_files[%d]: %s is on the never-send list (%s)", i, sf.Path, bad)
			}
			data, err := os.ReadFile(local)
			text := strings.TrimSpace(string(data))
			if err != nil || text == "" {
				if sf.Optional {
					notes = append(notes, fmt.Sprintf("secret_files[%d]: %s is missing or empty: skipped", i, sf.Path))
					continue
				}
				return nil, nil, fmt.Errorf("secret_files[%d]: %s cannot be read or is empty", i, sf.Path)
			}
			if !sf.LineForm(shared[sf.File] > 1) {
				values = append(values, sent{i, "", text})
				for _, l := range parse(text) {
					values = append(values, sent{i, l.Key, value(l.Raw)})
				}
				add(&order, texts, sf.File, text)
				continue
			}
			if lines, err = pick(sf, text); err != nil {
				return nil, nil, fmt.Errorf("secret_files[%d]: %s: %w", i, sf.Path, err)
			}
		}
		for _, k := range sortedKeys(sf.Set) {
			lines = append(lines, line{k, quote(sf.Set[k])})
		}
		for _, l := range lines {
			if keys[sf.File] == nil {
				keys[sf.File] = map[string]int{}
			}
			if prev, dup := keys[sf.File][l.Key]; dup {
				return nil, nil, fmt.Errorf("secret_files[%d]: %s is sent twice to %s (also by secret_files[%d])", i, l.Key, sf.File, prev)
			}
			keys[sf.File][l.Key] = i
			values = append(values, sent{i, l.Key, value(l.Raw)})
			add(&order, texts, sf.File, l.Key+"="+l.Raw)
		}
	}
	if err := checkValues(c, values); err != nil {
		return nil, nil, err
	}
	for _, p := range order {
		files = append(files, File{p, strings.Join(texts[p], "\n")})
	}
	return files, notes, nil
}

func add(order *[]string, texts map[string][]string, file, text string) {
	if _, ok := texts[file]; !ok {
		*order = append(*order, file)
	}
	texts[file] = append(texts[file], text)
}

// pick is the lines of an env-format text that the entry sends, renamed. A key it asks for that the file lacks is an error.
func pick(sf config.SecretFile, text string) ([]line, error) {
	all := parse(text)
	have := map[string]line{}
	for _, l := range all {
		have[l.Key] = l
	}
	want := all
	if len(sf.Keys) > 0 {
		want = nil
		for _, k := range sf.Keys {
			l, ok := have[k]
			if !ok {
				return nil, fmt.Errorf("has no key %s", k)
			}
			want = append(want, l)
		}
	}
	for from := range sf.Rename {
		if _, ok := have[from]; !ok {
			return nil, fmt.Errorf("has no key %s to rename", from)
		}
	}
	for i, l := range want {
		if to, ok := sf.Rename[l.Key]; ok {
			want[i].Key = to
		}
	}
	if len(want) == 0 && len(sf.Set) == 0 {
		return nil, errors.New("has no KEY=VALUE line to send")
	}
	return want, nil
}
