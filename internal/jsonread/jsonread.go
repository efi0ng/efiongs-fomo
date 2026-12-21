// Package jsonread reads the JSON a model harness writes: files whose shapes the Factory does not control, so a value
// is read as the decoded `any` and what is not the expected shape counts as absent, never a panic.
package jsonread

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AsMap is the value as a JSON object, nil when it is not one.
func AsMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// AsString is the value as a string, "" when it is not one.
func AsString(v any) string { s, _ := v.(string); return s }

// Object is the JSON object a string or byte slice holds, nil when it holds anything else.
func Object(v any) map[string]any {
	var text []byte
	switch t := v.(type) {
	case string:
		text = []byte(t)
	case []byte:
		text = t
	default:
		return nil
	}
	var value any
	if json.Unmarshal(text, &value) != nil {
		return nil
	}
	return AsMap(value)
}

// Number reads a count the way Python's `value or 0` does: absent and null are 0, a bool is 0 or 1; any other kind is
// an error, which makes the file unreadable rather than guessed.
func Number(v any) (float64, error) {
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

// Count is a token count: the number truncated toward zero.
func Count(v any) (int64, error) {
	f, err := Number(v)
	return int64(f), err
}

// RecordedCost is the cost a harness wrote, 0 when it wrote none.
func RecordedCost(v any) float64 {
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

// AtSeconds is a message's time as epoch seconds: an ISO string (UTC when it has no zone) or milliseconds since the
// epoch; nil when it is neither.
func AtSeconds(v any) *float64 {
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

// EachJSONLine calls fn for each object of a JSON-lines file, of the lines holding needle only (a 70 MB transcript
// is mostly lines nobody needs). A damaged line is skipped, or with strict it ends the read with its error.
func EachJSONLine(path string, needle []byte, strict bool, fn func(map[string]any) error) error {
	return EachJSONLineOf(path, [][]byte{needle}, strict, fn)
}

// EachJSONLineOf is EachJSONLine for the lines holding any of the needles; with none, every line.
func EachJSONLineOf(path string, needles [][]byte, strict bool, fn func(map[string]any) error) error {
	return EachJSONLineSkipping(path, needles, func([]byte) bool { return !strict }, fn)
}

// EachJSONLineSkipping is EachJSONLineOf where skip says, of a damaged line, whether to pass over it; one it does not
// skip ends the read with its error.
func EachJSONLineSkipping(path string, needles [][]byte, skip func(line []byte) bool, fn func(map[string]any) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 1<<20)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && holdsAny(line, needles) {
			var value any
			if err := json.Unmarshal(line, &value); err != nil {
				if !skip(line) {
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

func holdsAny(line []byte, needles [][]byte) bool {
	if len(needles) == 0 {
		return true
	}
	for _, needle := range needles {
		if bytes.Contains(line, needle) {
			return true
		}
	}
	return false
}

// Glob lists the files matching a path of name patterns below root (`*` and `*.jsonl` match one name each),
// sorted; a missing folder gives none.
func Glob(root string, parts ...string) []string {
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
			found = append(found, Glob(path, parts[1:]...)...)
		}
	}
	return found
}

func Mtime(path string) (float64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return float64(info.ModTime().UnixNano()) / 1e9, nil
}

// Span is the earliest and the latest of the times that exist.
func Span(times []*float64) (first, last *float64) {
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
