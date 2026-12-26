package sources

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// With a box file every box sends its health reading to the central Droplet's cistore, which gives the last hour of them in
// the cistore.reports answer the Monitor already asks for: no ssh call is made for health.

// BoxReadings are the boxes' readings of the last 60 minutes: each answer's, merged by time with those already held.
type BoxReadings struct {
	Told      bool          // this answer carried the boxes' readings; false when it failed or came from a cistore that sends none
	Listening time.Duration // how long that cistore had been listening for readings
	At        time.Time     // when the answer came
	Central   []MemoryReading
	Products  map[string][]MemoryReading // by product box name; only the box file's
}

// BoxStore holds the boxes' readings between answers and writes the central Droplet's to box-memory.jsonl. Only the reports
// source calls it.
type BoxStore struct {
	now      func() time.Time
	central  memoryHistory
	products map[string]*memoryHistory
}

// NewBoxStore is the store for the central Droplet and these product boxes. state is the monitor's state folder; "" keeps no
// history.
func NewBoxStore(products []string, state string, now func() time.Time) *BoxStore {
	s := &BoxStore{now: now, products: map[string]*memoryHistory{}}
	if state != "" {
		s.central.file = filepath.Join(state, memoryHistoryFile)
	}
	for _, name := range products {
		s.products[name] = &memoryHistory{}
	}
	return s
}

// take merges the boxes field of an answer into what is held. An answer with none (nil) adds nothing, but the history
// file is still written what it refused before.
func (s *BoxStore) take(field json.RawMessage) BoxReadings {
	var reply struct {
		ListeningS *int64                       `json:"listening_s"`
		Central    []json.RawMessage            `json:"central"`
		Products   map[string][]json.RawMessage `json:"products"`
	}
	if json.Unmarshal(field, &reply) != nil || reply.ListeningS == nil {
		s.central.appendLines(nil)
		return s.held()
	}
	now := s.now()
	s.central.load(now) // before the merge, so a reading the file holds is not written again
	s.central.appendLines(s.central.merge(reply.Central, now))
	for name, h := range s.products {
		h.merge(reply.Products[name], now)
	}
	out := s.held()
	out.Told, out.Listening = true, time.Duration(*reply.ListeningS)*time.Second
	return out
}

// merge adds the readings not yet held, and gives each as a history line, written from what was understood of it and never
// from the text received.
func (h *memoryHistory) merge(received []json.RawMessage, now time.Time) (lines []string) {
	seen := map[int64]bool{}
	for _, r := range h.have {
		seen[r.T] = true
	}
	for _, raw := range received {
		r, ok := ParseMemoryLine(string(raw))
		if !ok || seen[r.T] || len(windowOf([]MemoryReading{r}, now)) == 0 {
			continue
		}
		line, err := json.Marshal(r)
		if err != nil {
			continue
		}
		seen[r.T] = true
		h.have, lines = append(h.have, r), append(lines, string(line))
	}
	return lines
}

// held is the last hour as held now.
func (s *BoxStore) held() BoxReadings {
	now := s.now()
	s.central.load(now)
	s.central.have = windowOf(s.central.have, now)
	s.central.trim(now)
	out := BoxReadings{At: now, Central: append([]MemoryReading(nil), s.central.have...), Products: map[string][]MemoryReading{}}
	for name, h := range s.products {
		h.have = windowOf(h.have, now)
		out.Products[name] = append([]MemoryReading(nil), h.have...)
	}
	return out
}
