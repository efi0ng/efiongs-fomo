package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"path/filepath"
	"strings"
)

var piOver = map[string]bool{"stop": true, "error": true, "aborted": true, "length": true}

// piUsage is a PI assistant message's use; the cost is what PI worked out (0 for a model it has no price for).
func piUsage(entry, msg map[string]any) (prices.Message, error) {
	raw := asMap(msg["usage"])
	m := prices.Message{Model: asString(msg["model"]), Recorded: recordedCost(asMap(raw["cost"])["total"])}
	stamp := msg["timestamp"]
	if n, isNumber := stamp.(float64); stamp == nil || stamp == "" || isNumber && n == 0 {
		stamp = entry["timestamp"]
	}
	m.At = atSeconds(stamp)
	for kind, key := range map[int]string{prices.KindInput: "input", prices.KindOutput: "output", prices.KindCacheRead: "cacheRead", prices.KindCacheWrite5m: "cacheWrite"} {
		n, err := count(raw[key])
		if err != nil {
			return m, err
		}
		m.Tokens[kind] = n
	}
	return m, nil
}

func isPIAssistantUsage(entry map[string]any) (map[string]any, bool) {
	msg := asMap(entry["message"])
	return msg, entry["type"] == "message" && msg != nil && msg["role"] == "assistant" && asMap(msg["usage"]) != nil
}

// PI: ~/.pi/agent/sessions/<folder>/, a file for each session and, under its name, one for each subagent's run.
func piRoot(home string) string { return filepath.Join(home, ".pi", "agent", "sessions") }

func piStatus(home string) (*reading, error) {
	root := piRoot(home)
	files, err := newestFirst(glob(root, "*", "*.jsonl")) // the turn is the newest session's, never a subagent's
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}
	subagents := glob(root, "*", "*", "*", "run-*", "session.jsonl")
	var last map[string]any
	usages := []prices.Message{}
	for _, path := range append(append([]string{}, files...), subagents...) {
		err := eachJSONLine(path, nil, false, func(entry map[string]any) error {
			msg := asMap(entry["message"])
			if entry["type"] != "message" || msg == nil {
				return nil
			}
			if path == files[0] {
				last = msg
			}
			if _, ok := isPIAssistantUsage(entry); ok {
				m, err := piUsage(entry, msg)
				if m.Model != "" {
					usages = append(usages, m)
				}
				return err
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	latest, err := maxMtime(append([]string{files[0]}, subagents...))
	if err != nil {
		return nil, err
	}
	read := &reading{mtime: latest, usages: usages, readable: true}
	if last != nil && lastLineIsWhole(files[0]) {
		read.turn = turnRunning
		if stop, _ := last["stopReason"].(string); last["role"] == "assistant" && piOver[stop] {
			read.turn = turnOver
			if stop == "error" {
				read.stopped = stoppedBy(asString(last["errorMessage"]), nil, "")
			}
		}
	}
	return read, nil
}

// piHeader is a session's id and working folder from its first line only (the file's name carries a time before the
// id); the name's stem when unreadable.
func piHeader(path string) (id string, folder *string) {
	id = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	var header map[string]any
	_ = eachFirstLine(path, func(entry map[string]any) { header = entry })
	if header["type"] != "session" {
		return id, nil
	}
	if s, ok := header["id"].(string); ok {
		id = s
	}
	if s, ok := header["cwd"].(string); ok {
		folder = &s
	}
	return id, folder
}

func readPISession(paths []string) (usages []prices.Message, first, last *float64, readable bool) {
	var times []*float64
	usages = []prices.Message{}
	for _, path := range paths {
		err := eachJSONLine(path, nil, true, func(entry map[string]any) error {
			times = append(times, atSeconds(entry["timestamp"]))
			if msg, ok := isPIAssistantUsage(entry); ok {
				m, err := piUsage(entry, msg)
				if m.Model != "" {
					usages = append(usages, m)
				}
				return err
			}
			return nil
		})
		if err != nil {
			return nil, nil, nil, false
		}
	}
	first, last = span(times)
	return usages, first, last, true
}

// piSessions: a PI session file with its subagents' runs (`<folder>/<session>/<n>/run-<k>/session.jsonl`) is one
// session; its working folder is the header line's `cwd`. Only a changed session's files are read in full.
func piSessions(home string, since float64) ([]sessionRead, []string, error) {
	root := piRoot(home)
	groups := map[string][]string{}
	var keys []string
	note := func(key, path string, top bool) {
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		if top {
			groups[key] = append([]string{path}, groups[key]...)
		} else {
			groups[key] = append(groups[key], path)
		}
	}
	for _, path := range glob(root, "*", "*.jsonl") {
		note(filepath.Base(filepath.Dir(path))+"/"+strings.TrimSuffix(filepath.Base(path), ".jsonl"), path, true)
	}
	for _, path := range glob(root, "*", "*", "*", "run-*", "session.jsonl") {
		run := filepath.Dir(path)
		session := filepath.Dir(filepath.Dir(run))
		note(filepath.Base(filepath.Dir(session))+"/"+filepath.Base(session), path, false)
	}
	reads, present := []sessionRead{}, map[string]bool{}
	for _, key := range sortedKeys(keys) {
		paths := groups[key]
		id, folder := piHeader(paths[0])
		present[id] = true
		changed := false
		for _, path := range paths {
			at, err := mtime(path)
			if err != nil {
				return nil, nil, err
			}
			changed = changed || at > since
		}
		if changed {
			usages, first, last, readable := readPISession(paths)
			reads = append(reads, sessionRead{harness: "pi", id: &id, folder: folder, first: first, last: last, usages: usages, readable: readable})
		}
	}
	return reads, setList(present), nil
}
