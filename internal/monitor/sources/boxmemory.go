package sources

import (
	"encoding/json"
	"time"
)

// What a box says about its memory: its memory timer writes one JSON line every minute (internal/cibox/memory; the format is
// formats/testdata/box-memory.json). The lines come with the pods' reports (boxreadings.go).
const (
	MemoryWindow      = 60 * time.Minute    // what the graph shows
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

// ParseMemoryLine is the reading on a line; not ok for a line that is not a reading the words can divide by (the history file
// may hold other text).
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
