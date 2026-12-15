package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A harness's files hold JSON of shapes this tool does not control: values are read as the decoded `any`, and what is
// not the expected shape counts as absent, never a panic.

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

func asString(v any) string { s, _ := v.(string); return s }

// number reads a count the way Python's `value or 0` does: absent and null are 0, a bool is 0 or 1; any other kind is
// an error, which makes the file unreadable rather than guessed.
func number(v any) (float64, error) {
	switch n := v.(type) {
	case nil:
		return 0, nil
	case float64:
		return n, nil
	case int64:
		return float64(n), nil
	case bool:
		if n {
			return 1, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("not a number: %T", v)
}

// count is a token count: the number truncated toward zero.
func count(v any) (int64, error) {
	f, err := number(v)
	return int64(f), err
}

// recordedCost is the cost a harness wrote, 0 when it wrote none.
func recordedCost(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case bool:
		if n {
			return 1
		}
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	}
	return 0
}

var isoLayouts = []string{
	"2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05Z07:00", "2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05Z0700",
	"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02",
}

// atSeconds is a message's time as epoch seconds: an ISO string (UTC when it has no zone) or milliseconds since the
// epoch; nil when it is neither.
func atSeconds(v any) *float64 {
	var seconds float64
	switch t := v.(type) {
	case string:
		for _, layout := range isoLayouts {
			if moment, err := time.Parse(layout, t); err == nil {
				seconds = float64(moment.UnixMicro()) / 1e6
				return &seconds
			}
		}
		return nil
	case float64:
		seconds = t / 1000
	case int64:
		seconds = float64(t) / 1000
	default:
		return nil
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil
	}
	return &seconds
}

// eachJSONLine calls fn for each object of a JSON-lines file, of the lines holding needle only (a 70 MB transcript
// is mostly lines nobody needs). A damaged line is skipped, or with strict it ends the read with its error.
func eachJSONLine(path string, needle []byte, strict bool, fn func(map[string]any) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 1<<20)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, needle) {
			var value any
			if err := json.Unmarshal(line, &value); err != nil {
				if strict {
					return err
				}
			} else if object, ok := value.(map[string]any); ok {
				if err := fn(object); err != nil {
					return err
				}
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// lastLineIsWhole is whether the file's last non-blank line is a JSON object (a line cut mid-write is not).
func lastLineIsWhole(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := bytes.FieldsFunc(data, func(r rune) bool { return r == '\n' || r == '\r' })
	for len(lines) > 0 && len(bytes.TrimSpace(lines[len(lines)-1])) == 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return false
	}
	var value any
	if json.Unmarshal(lines[len(lines)-1], &value) != nil {
		return false
	}
	_, ok := value.(map[string]any)
	return ok
}

// glob lists the files matching a path of name patterns below root (`*` and `*.jsonl` match one name each),
// sorted; a missing folder gives none.
func glob(root string, parts ...string) []string {
	if len(parts) == 0 {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var found []string
	for _, entry := range entries {
		if ok, _ := filepath.Match(parts[0], entry.Name()); !ok {
			continue
		}
		path := filepath.Join(root, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		switch {
		case len(parts) == 1 && !info.IsDir():
			found = append(found, path)
		case len(parts) > 1 && info.IsDir():
			found = append(found, glob(path, parts[1:]...)...)
		}
	}
	return found
}

func mtime(path string) (float64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return float64(info.ModTime().UnixNano()) / 1e9, nil
}

func maxMtime(paths []string) (float64, error) {
	var latest float64
	for i, path := range paths {
		at, err := mtime(path)
		if err != nil {
			return 0, err
		}
		if i == 0 || at > latest {
			latest = at
		}
	}
	return latest, nil
}

// newestFirst sorts by modification time, newest first.
func newestFirst(paths []string) ([]string, error) {
	times := map[string]float64{}
	for _, path := range paths {
		at, err := mtime(path)
		if err != nil {
			return nil, err
		}
		times[path] = at
	}
	sorted := append([]string(nil), paths...)
	sort.SliceStable(sorted, func(i, j int) bool { return times[sorted[i]] > times[sorted[j]] })
	return sorted, nil
}

// span is the earliest and the latest of the times that exist.
func span(times []*float64) (first, last *float64) {
	for _, at := range times {
		if at == nil {
			continue
		}
		if first == nil || *at < *first {
			first = at
		}
		if last == nil || *at > *last {
			last = at
		}
	}
	return first, last
}

var (
	loginPrefix = regexp.MustCompile(`^\s*401\b`)
	limitCode   = "subscription_sharing_usage_limit_exceeded" // OpenAI's error code for the ChatGPT plan's limit (HTTP 429)
)

// stoppedBy is "login" when OpenAI refused the login (a 401, OpenCode's `provider.auth`), "limit" when its error
// names the plan's limit; anything else is "", never a guess.
func stoppedBy(text string, status any, kind string) string {
	if strings.Contains(text, limitCode) {
		return "limit"
	}
	if n, ok := status.(float64); ok && n == 401 || kind == "provider.auth" || loginPrefix.MatchString(text) {
		return "login"
	}
	return ""
}

// eachFirstLine calls fn with the file's first line when it is a JSON object.
func eachFirstLine(path string, fn func(map[string]any)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	line, _ := bufio.NewReader(file).ReadBytes('\n')
	var value any
	if json.Unmarshal(line, &value) == nil {
		if object, ok := value.(map[string]any); ok {
			fn(object)
		}
	}
	return nil
}

func sortedKeys(keys []string) []string {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	return sorted
}

// setList is a set's members, sorted, never nil.
func setList(set map[string]bool) []string {
	list := make([]string, 0, len(set))
	for member := range set {
		list = append(list, member)
	}
	sort.Strings(list)
	return list
}
