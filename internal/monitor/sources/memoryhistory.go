package sources

import (
	"os"
	"sort"
	"strings"
	"time"
)

// memoryHistory is one box's readings of the last 60 minutes, and the history file where the CI box's are kept: 14 days,
// one reading to a line.
type memoryHistory struct {
	file    string // the history file; empty keeps no history
	loaded  bool
	have    []MemoryReading
	pending []string // lines the history file refused; tried again at the next read
	trimmed time.Time
}

// load reads the file the first time it is called and returns every reading it holds; nothing after that.
func (h *memoryHistory) load(now time.Time) []MemoryReading {
	if h.loaded {
		return nil
	}
	h.loaded = true
	past := h.history(now)
	h.have = windowOf(past, now)
	return past
}

func windowOf(readings []MemoryReading, now time.Time) []MemoryReading {
	var kept []MemoryReading
	for _, r := range readings {
		if !r.At().Before(now.Add(-MemoryWindow)) && !r.At().After(now.Add(MemoryClockSkew)) {
			kept = append(kept, r)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].T < kept[j].T })
	return kept
}

// history is every reading in the file that is understood and not from the future.
func (h *memoryHistory) history(now time.Time) []MemoryReading {
	var found []MemoryReading
	for _, line := range h.fileLines() {
		if r, ok := ParseMemoryLine(line); ok && !r.At().After(now.Add(MemoryClockSkew)) {
			found = append(found, r)
		}
	}
	return found
}

func (h *memoryHistory) fileLines() []string {
	if h.file == "" {
		return nil
	}
	data, err := os.ReadFile(h.file)
	if err != nil {
		return nil
	}
	return strings.Split(string(data), "\n")
}

// appendLines writes the new lines after any the file refused before; what it cannot write stays pending for the next read.
func (h *memoryHistory) appendLines(lines []string) {
	h.pending = append(h.pending, lines...)
	if h.file == "" {
		h.pending = nil
		return
	}
	if len(h.pending) == 0 {
		return
	}
	f, err := os.OpenFile(h.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(h.pending, "\n") + "\n"); err == nil {
		h.pending = nil
	}
}

// trim drops the lines older than 14 days (and any that are not readings), at start and then once an hour; the lines it keeps are
// kept as they are.
func (h *memoryHistory) trim(now time.Time) {
	if h.file == "" || now.Sub(h.trimmed) < memoryTrimEvery {
		return
	}
	h.trimmed = now
	TrimMemoryFile(h.file, now)
}

// TrimMemoryFile rewrites the history file with the readings from the last 14 days, whole and in their order.
func TrimMemoryFile(file string, now time.Time) {
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if r, ok := ParseMemoryLine(line); ok && !r.At().Before(now.Add(-memoryKeep)) {
			kept = append(kept, line)
		}
	}
	text := ""
	if len(kept) > 0 {
		text = strings.Join(kept, "\n") + "\n"
	}
	if text == string(data) {
		return
	}
	tmp := file + ".tmp"
	if os.WriteFile(tmp, []byte(text), 0o600) != nil {
		return
	}
	if os.Rename(tmp, file) != nil {
		_ = os.Remove(tmp)
	}
}
