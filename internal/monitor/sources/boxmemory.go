package sources

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// What the CI box says about its memory: its memory timer runs every minute and writes one JSON line to the journal (internal/cibox/memory;
// the format is formats/testdata/box-memory.json). This source asks for the lines it has not seen, over SSH like the
// merge and tools sources and as a source of its own, so a failed read never changes what those say. A failed or missing read
// adds nothing: the words see the newest reading's age.
const (
	MemoryWindow      = 60 * time.Minute    // what the graph shows, and the furthest back one read goes
	memoryKeep        = 14 * 24 * time.Hour // what the history file keeps
	memoryHistoryFile = "box-memory.jsonl"
	memoryTrimEvery   = time.Hour
	MemoryClockSkew   = 2 * time.Minute // a reading further ahead than this is the box's clock being wrong, never a reading
)

// memoryCore are the fields the words divide by or show; a line without one (or with it null) is not read as zero.
var memoryCore = []string{"t", "mem_total_mb", "mem_available_mb", "swap_total_mb", "swap_free_mb", "load1", "cpus"}

// TopProcess is one of the processes using the most memory.
type TopProcess struct {
	Name string  `json:"name"`
	User string  `json:"user"`
	MB   float64 `json:"mb"`
}

// MemoryReading is one line of the box's script. The pressure figures are nil when the box has no pressure file.
type MemoryReading struct {
	T              int64        `json:"t"`
	MemTotalMB     float64      `json:"mem_total_mb"`
	MemAvailableMB float64      `json:"mem_available_mb"`
	SwapTotalMB    float64      `json:"swap_total_mb"`
	SwapFreeMB     float64      `json:"swap_free_mb"`
	Load1          float64      `json:"load1"`
	CPUs           int          `json:"cpus"`
	PSIAvg10       *float64     `json:"psi_some_avg10"`
	PSIAvg60       *float64     `json:"psi_some_avg60"`
	Top            []TopProcess `json:"top"`
}

// At is the reading's own time.
func (r MemoryReading) At() time.Time { return time.Unix(r.T, 0).UTC() }

// ParseMemoryLine is a journal line's reading; not ok for a line that is not a reading the words can divide by (the journal also
// holds other text).
func ParseMemoryLine(line string) (MemoryReading, bool) {
	var r MemoryReading
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(line), &r) != nil || json.Unmarshal([]byte(line), &fields) != nil {
		return MemoryReading{}, false
	}
	for _, key := range memoryCore {
		if v, has := fields[key]; !has || string(v) == "null" {
			return MemoryReading{}, false
		}
	}
	ok := r.T > 0 && r.MemTotalMB > 0 && r.CPUs > 0 && r.MemAvailableMB >= 0 && r.MemAvailableMB <= r.MemTotalMB &&
		r.SwapTotalMB >= 0 && r.SwapFreeMB >= 0 && r.SwapFreeMB <= r.SwapTotalMB && r.Load1 >= 0
	return r, ok
}

// BoxMemory is the readings of the last 60 minutes, oldest first.
type BoxMemory struct{ Readings []MemoryReading }

type boxMemory struct {
	memoryHistory
	box    Box
	now    func() time.Time
	cursor int64 // the newest reading taken from the journal or the file; the next journal read starts after it
}

// BoxMemorySource asks every 60 s. state is the monitor's state folder, where box-memory.jsonl keeps 14 days of readings for agents
// to read (never shown in the window); "" keeps none.
func BoxMemorySource(b Box, now func() time.Time, state string) Source {
	m := &boxMemory{box: b, now: now}
	if state != "" {
		m.file = filepath.Join(state, memoryHistoryFile)
	}
	return Named{N: "box_memory", L: "CI box memory", Do: m.read}
}

func (m *boxMemory) read() (any, error) {
	now := m.now()
	for _, r := range m.load(now) {
		m.cursor = max(m.cursor, r.T)
	}
	m.fetch(now)
	m.have = windowOf(m.have, now)
	m.trim(now)
	return BoxMemory{Readings: append([]MemoryReading(nil), m.have...)}, nil
}

// since is where the journal read starts: after the newest reading seen, so a monitor that was closed overnight catches up the
// history file (14 days back at most); with no history it asks for the window only.
func (m *boxMemory) since(now time.Time) int64 {
	bound := now.Add(-MemoryWindow)
	if m.file != "" {
		bound = now.Add(-memoryKeep)
	}
	if m.cursor == 0 {
		return now.Add(-MemoryWindow).Unix()
	}
	return max(m.cursor+1, bound.Unix())
}

// fetch adds the lines newer than the newest reading it has. A reading from the future never moves the cursor.
func (m *boxMemory) fetch(now time.Time) {
	peer, err := m.box.FindPeer()
	if err != nil || peer == nil {
		m.appendLines(nil)
		return
	}
	since := m.since(now)
	code, out := m.box.ssh(peer.IP, fmt.Sprintf("journalctl -u %s --since @%d -o cat", remote.Quote(m.box.Facts.MemoryUnit), since))
	if code != 0 {
		m.appendLines(nil)
		return
	}
	seen := map[int64]bool{}
	for _, r := range m.have {
		seen[r.T] = true
	}
	var raw []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		r, ok := ParseMemoryLine(line)
		if !ok || seen[r.T] || r.T < since || r.At().After(now.Add(MemoryClockSkew)) {
			continue
		}
		seen[r.T] = true
		m.cursor = max(m.cursor, r.T)
		m.have = append(m.have, r)
		raw = append(raw, line)
	}
	m.appendLines(raw)
}
