package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// has says whether a harness's own store holds an "openai" login, as `present` or `missing`: it answers from the entry itself, not
// from the file's presence, and never reads a value out. A store that cannot be read is `missing`.
func has(harness string, out io.Writer, e env) int {
	var found bool
	switch harness {
	case "pi":
		found = piHas(e.home)
	case "opencode":
		found = opencodeHas(e)
	default:
		fmt.Fprintln(out, usage)
		return exitUsage
	}
	answer := "missing"
	if found {
		answer = "present"
	}
	fmt.Fprintln(out, answer)
	return 0
}

func piHas(home string) bool {
	data, err := os.ReadFile(filepath.Join(home, ".pi", "agent", "auth.json"))
	if err != nil {
		return false
	}
	var entries map[string]json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return false
	}
	entry, ok := entries["openai"]
	return ok && string(entry) != "null" && string(entry) != "{}"
}

// opencodeHas is whether the credential table has an active row of the "openai" integration. The database is never made or
// written here: a file that is not there is missing.
func opencodeHas(e env) bool {
	path := e.opencodeDB()
	if info, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err != nil || info.IsDir() {
		return false
	}
	db, err := openDB(path)
	if err != nil {
		return false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), busyWait+5*time.Second)
	defer cancel()
	var one int
	err = db.QueryRowContext(ctx, "SELECT 1 FROM credential WHERE integration_id = 'openai' AND active = 1 LIMIT 1").Scan(&one)
	return err == nil
}
