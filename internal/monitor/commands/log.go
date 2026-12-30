package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// keepLogs is how many command logs a folder keeps, and more while the older ones may still be running; the folder also holds monitor.log, which is not one.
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
	for _, path := range old[:max(0, len(old)-(keepLogs-1))] {
		if info, err := os.Stat(path); err == nil && now.Sub(info.ModTime()) < sources.MayRunFor {
			continue
		}
		_ = os.Remove(path)
	}
	head := "# {\"action\": " + quoted(action) + ", \"title\": " + quoted(title) + "}\n"
	// A name already taken (two commands in one millisecond) moves this one a millisecond on, so no log overwrites another and the
	// names still sort by start.
	for at := now.Local(); ; at = at.Add(time.Millisecond) {
		path := filepath.Join(dir, at.Format("20060102-150405")+"-"+at.Format(".000")[1:]+".log")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return path, err
		}
		_, err = f.WriteString(head)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
}
