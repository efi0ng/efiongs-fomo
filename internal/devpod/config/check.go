package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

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

// EntryName is an entry as a message names it: its name, or its position when it has no plain one.
func EntryName(i int, name string) string {
	if nameRe.MatchString(name) {
		return name
	}
	return fmt.Sprintf("targets[%d]", i)
}

// KeyName is a key as a message names it: one that is no plain key is quoted, so the message stays on one line.
func KeyName(key string) string {
	if nameRe.MatchString(key) {
		return key
	}
	return strconv.Quote(key)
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
				return &TargetError{Entry: EntryName(i, name), Key: badKey(key, entry[key])}
			}
		}
	}
	var m machineFile
	if _, err := toml.Decode(text, &m); err != nil {
		return errors.New("a value is not of the machine file's form")
	}
	return Config{Files: m.Files, Targets: m.Targets}.validateTargets()
}

// badKey names what is at fault in a key that does not fit: secret_files.<key> when it is one of a secret file's.
func badKey(key string, value any) string {
	if strings.EqualFold(key, "secret_files") {
		files, _ := value.([]map[string]any)
		for _, file := range files {
			for _, k := range slices.Sorted(maps.Keys(file)) {
				if !targetKeyOK(key, []map[string]any{{k: file[k]}}) {
					return "secret_files." + KeyName(k)
				}
			}
		}
	}
	return KeyName(key)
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
