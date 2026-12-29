package devpodsettings

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// withTargets is the whole machine file: own (the machine's own keys), then one [[targets]] list, the box file's entries with what the extra file adds to them
// and then the extra file's full entries, then the extra file's other tables. Targets dev-pod would refuse are refused here.
func (c Computer) withTargets(own string) (string, error) {
	var box []config.Target
	var extraName string
	if p := c.Box.DevPod; p != nil {
		box, extraName = p.Targets, path.Base(p.ExtraFile)
	}
	tables, missing, err := c.extra()
	if err != nil {
		return "", err
	}
	// The loader takes a key in any case, so the list is found in any.
	var spelled []string
	for key := range tables {
		if strings.EqualFold(key, "targets") {
			spelled = append(spelled, key)
		}
	}
	if len(spelled) > 1 {
		return "", Refused(fmt.Sprintf("the extra text %s gives targets twice, in two spellings", extraName))
	}
	var added []map[string]any
	if len(spelled) == 1 {
		var ok bool
		if added, ok = tableList(tables[spelled[0]]); !ok {
			return "", Refused(fmt.Sprintf("the extra text %s gives targets in another form than [[targets]]", extraName))
		}
		delete(tables, spelled[0])
	}
	entries, err := join(box, added)
	if err != nil {
		return "", err
	}
	text := own
	if len(entries) > 0 {
		tail, err := encode(map[string]any{"targets": entries})
		if err != nil {
			return "", err
		}
		text += "\n" + tail
	}
	if len(tables) > 0 {
		tail, err := encode(tables)
		if err != nil {
			return "", err
		}
		text += "\n" + tail
		if _, err := toml.Decode(text, &map[string]any{}); err != nil {
			return "", Refused(fmt.Sprintf("the extra text %s does not fit the file: a table is given twice", extraName))
		}
	}
	var refused *config.TargetError
	switch err := config.CheckMachine(text); {
	case errors.As(err, &refused):
		return "", Refused(fmt.Sprintf("the target %s: %s is missing or not what dev-pod takes", refused.Entry, refused.Key))
	case err != nil:
		return "", Refused("dev-pod would refuse the file: " + err.Error())
	}
	if missing != "" && c.Say != nil {
		c.Say(fmt.Sprintf("the extra file %s is missing: the machine file is written without its additions", missing))
	}
	return text, nil
}

// extra is the tables of the box file's extra file, below this computer's local folder. Tables only, so no key of the machine file can be given twice.
// A file that is not there adds nothing (its tooling writes it when it has something to say): missing is then its name.
func (c Computer) extra() (tables map[string]any, missing string, err error) {
	if c.Box.DevPod == nil || c.Box.DevPod.ExtraFile == "" {
		return nil, "", nil
	}
	rel := c.Box.DevPod.ExtraFile
	data, err := os.ReadFile(filepath.Join(cibox.LocalFolder(c.Where), filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, path.Base(rel), nil
	}
	if err != nil {
		return nil, "", Refused(fmt.Sprintf("the extra text %s cannot be read", path.Base(rel)))
	}
	if _, err := toml.Decode(cibox.LF(string(data)), &tables); err != nil {
		return nil, "", Refused(fmt.Sprintf("the extra text %s is not TOML", path.Base(rel)))
	}
	for key, v := range tables {
		switch v.(type) {
		case map[string]any, []map[string]any:
		default:
			return nil, "", Refused(fmt.Sprintf("the extra text %s gives the key %s: it holds tables only", path.Base(rel), config.KeyName(key)))
		}
	}
	return tables, "", nil
}

// join is the box file's entries, then the extra file's own. An extra entry with a box file entry's name only adds its secret files to that one.
func join(box []config.Target, added []map[string]any) ([]map[string]any, error) {
	// Through TOML, so both sides are in the file's own terms.
	text, err := encode(struct {
		Targets []config.Target `toml:"targets"`
	}{box})
	if err != nil {
		return nil, err
	}
	var own struct {
		Targets []map[string]any `toml:"targets"`
	}
	if _, err := toml.Decode(text, &own); err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i, t := range box {
		if t.Name != "" {
			at[t.Name] = i
		}
	}
	entries := own.Targets
	for _, written := range added {
		add, twice := lowerKeys(written)
		name, _ := add["name"].(string)
		i, found := at[name]
		if !found {
			i = len(entries)
		}
		entry := config.EntryName(i, name)
		if len(twice) > 0 {
			return nil, Refused(fmt.Sprintf("the target %s: %s is given twice, in two spellings", entry, config.KeyName(twice[0])))
		}
		if !found {
			entries = append(entries, add)
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(add)) {
			if key != "name" && key != "secret_files" {
				return nil, Refused(fmt.Sprintf("the target %s: %s is not for the extra file, which adds only secret_files to a box file entry", entry, config.KeyName(key)))
			}
		}
		more, ok := tableList(add["secret_files"])
		if !ok {
			return nil, Refused(fmt.Sprintf("the target %s: secret_files is not a list of tables", entry))
		}
		if len(more) > 0 {
			have, _ := tableList(entries[i]["secret_files"])
			entries[i]["secret_files"] = append(have, more...)
		}
	}
	return entries, nil
}

// lowerKeys is an entry with its keys in lower case, as the loader takes them in any; twice are those given in more than one spelling.
func lowerKeys(entry map[string]any) (out map[string]any, twice []string) {
	out = make(map[string]any, len(entry))
	for _, key := range slices.Sorted(maps.Keys(entry)) {
		low := strings.ToLower(key)
		if _, there := out[low]; there {
			twice = append(twice, low)
		}
		out[low] = entry[key]
	}
	return out, twice
}

// tableList is a decoded value as a list of tables: written [[x]] or as a list of inline tables. A value left out is an empty list.
func tableList(v any) ([]map[string]any, bool) {
	switch list := v.(type) {
	case nil:
		return nil, true
	case []map[string]any:
		return list, true
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			table, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, table)
		}
		return out, true
	}
	return nil, false
}

func encode(v any) (string, error) {
	var out bytes.Buffer
	if err := toml.NewEncoder(&out).Encode(v); err != nil {
		return "", err
	}
	return strings.TrimLeft(out.String(), "\n"), nil
}
