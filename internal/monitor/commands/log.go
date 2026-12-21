package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// keepLogs is how many command logs a folder keeps; the folder also holds monitor.log, which is not one.
const keepLogs = 20

func quoted(s string) string {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(out.String())
}

// NewLog creates the log of a command about to start in dir (its first line names it, in the format the readers read), pruning the old
// ones; it returns the log's path. Logs are named by their start time.
func NewLog(dir, action, title string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "[0-9]*.log"))
	sort.Strings(old)
	for len(old) > keepLogs-1 {
		_ = os.Remove(old[0])
		old = old[1:]
	}
	at := now.Local()
	path := filepath.Join(dir, at.Format("20060102-150405")+"-"+at.Format(".000")[1:]+".log")
	head := "# {\"action\": " + quoted(action) + ", \"title\": " + quoted(title) + "}\n"
	return path, os.WriteFile(path, []byte(head), 0o600)
}
