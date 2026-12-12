// Package agentsettings sets one harness's default model, and registers a PI extension, in the work user's settings
// file. The file is merged, never replaced: every other key stays, and a file that does not parse is refused and left
// as it is.
package agentsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Change is what to set in the file. A zero field is left alone.
type Change struct {
	ModelKey  string // "model" or "defaultModel"
	Model     string
	Extension string // a path added once to the "extensions" list
	Schema    string // written as "$schema" only when the file is created

	DropModel     bool   // remove the model key (the caller has checked it still holds what the tool set)
	DropExtension string // an entry removed from the "extensions" list
}

// Read returns the model key's value of the file at path ("" when the file or the key is absent). A file that does
// not parse is an error.
func Read(path, key string) (string, error) {
	doc, _, err := load(path)
	if err != nil {
		return "", err
	}
	s, _ := doc[key].(string)
	return s, nil
}

func load(path string) (map[string]any, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	doc := map[string]any{}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, true, fmt.Errorf("%s is not valid JSON, left as it is: %w", path, err)
	}
	return doc, true, nil
}

// Merge applies c to the file at path, creating it when absent.
func Merge(path string, c Change) error {
	doc, existed, err := load(path)
	if err != nil {
		return err
	}
	if !existed && c.Schema != "" {
		doc["$schema"] = c.Schema
	}
	if c.Model != "" {
		doc[c.ModelKey] = c.Model
	}
	if c.DropModel {
		delete(doc, c.ModelKey)
	}
	if c.DropExtension != "" {
		list, _ := doc["extensions"].([]any)
		kept := make([]any, 0, len(list))
		for _, e := range list {
			if e != any(c.DropExtension) {
				kept = append(kept, e)
			}
		}
		if len(kept) > 0 {
			doc["extensions"] = kept
		} else {
			delete(doc, "extensions")
		}
	}
	if c.Extension != "" {
		list, _ := doc["extensions"].([]any)
		if !slices.Contains(list, any(c.Extension)) {
			list = append(list, c.Extension)
		}
		doc["extensions"] = list
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	return writeAtomic(path, buf.Bytes())
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
