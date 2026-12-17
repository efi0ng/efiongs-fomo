package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writePI puts the token in PI's auth.json as an API key under "openai" only and keeps the file's other entries. The file
// is replaced whole (a temp file beside it, then a rename), so PI, which re-reads it when it changes, never sees half of it.
func writePI(home, access string) (string, error) {
	dir := filepath.Join(home, ".pi", "agent")
	path := filepath.Join(dir, "auth.json")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	entries := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", err
	default:
		var generic any
		if json.Unmarshal(data, &generic) != nil {
			return "", refusal("pi: auth.json is not JSON; left as it is")
		}
		if json.Unmarshal(data, &entries) != nil || entries == nil {
			return "", refusal("pi: auth.json is not a JSON object; left as it is")
		}
	}
	entry, err := json.Marshal(map[string]string{"type": "api_key", "key": access})
	if err != nil {
		return "", err
	}
	entries["openai"] = entry
	out, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(dir, "auth.json.*.tmp") // made 0600
	if err != nil {
		return "", err
	}
	_, werr := temp.Write(out)
	cerr := temp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(temp.Name())
		return "", err
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		os.Remove(temp.Name())
		return "", err
	}
	return "pi: written", nil
}
