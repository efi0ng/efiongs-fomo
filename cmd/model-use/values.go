package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/jsonread"
)

// A harness's files hold JSON of shapes this tool does not control; internal/jsonread reads them.
var (
	asMap        = jsonread.AsMap
	asString     = jsonread.AsString
	jsonObject   = jsonread.Object
	number       = jsonread.Number
	count        = jsonread.Count
	recordedCost = jsonread.RecordedCost
	atSeconds    = jsonread.AtSeconds
	eachJSONLine = jsonread.EachJSONLine
	glob         = jsonread.Glob
	mtime        = jsonread.Mtime
	span         = jsonread.Span
)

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
