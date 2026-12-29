package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/BurntSushi/toml"
)

// TargetError is a `[[targets]]` entry the loader refuses. Entry and Key name the place and hold no value of the file; Error may quote one.
type TargetError struct {
	Entry string // the entry's name, or targets[i] when it has no plain one
	Key   string
	err   error
}

func (e *TargetError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("%s: %s is not a key or a value an entry takes", e.Entry, e.Key)
	}
	return e.err.Error()
}

func (e *TargetError) Unwrap() error { return e.err }

func entryName(i int, name string) string {
	if nameRe.MatchString(name) {
		return name
	}
	return fmt.Sprintf("targets[%d]", i)
}

// CheckMachine holds the targets of a machine file's text to what Load holds them to when no project file adds to the machine file: a refused entry is
// a *TargetError.
func CheckMachine(text string) error {
	var entries struct {
		Targets []map[string]any `toml:"targets"`
	}
	if _, err := toml.Decode(text, &entries); err != nil {
		return errors.New("targets is not a list of tables")
	}
	// One key at a time: the decoder's own message for an unknown key or a wrong type does not name the entry, and may quote the value.
	for i, entry := range entries.Targets {
		for _, key := range slices.Sorted(maps.Keys(entry)) {
			if !targetKeyOK(key, entry[key]) {
				name, _ := entry["name"].(string)
				return &TargetError{Entry: entryName(i, name), Key: key}
			}
		}
	}
	var m machineFile
	if _, err := toml.Decode(text, &m); err != nil {
		return errors.New("a value is not of the machine file's form")
	}
	return Config{Files: m.Files, Targets: m.Targets}.validateTargets()
}

// targetKeyOK is whether an entry may hold key with this value: the key is known and the value of its type.
func targetKeyOK(key string, value any) bool {
	var one bytes.Buffer
	if err := toml.NewEncoder(&one).Encode(map[string]any{"targets": []map[string]any{{key: value}}}); err != nil {
		return false
	}
	var m machineFile
	md, err := toml.Decode(one.String(), &m)
	return err == nil && len(md.Undecoded()) == 0
}
