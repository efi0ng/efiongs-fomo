package lease

import (
	"encoding/json"
	"io"
	"time"
)

// event is one progress line: what the renting is doing now.
type event struct {
	At           time.Time `json:"at"`
	Event        string    `json:"event"` // waiting, running, dropped, failed_start, card_pod
	Cards        []string  `json:"cards,omitempty"`
	Provider     string    `json:"provider,omitempty"`
	Card         string    `json:"card,omitempty"`
	PricePerHour float64   `json:"price_per_hour,omitempty"`
	Why          string    `json:"why,omitempty"`
	FailedStarts int       `json:"failed_starts"`
}

// progress writes each event as one JSON line, as it happens; a nil writer says nothing.
type progress struct {
	w     io.Writer
	clock Clock
}

func (p progress) say(e event) {
	if p.w == nil {
		return
	}
	e.At = p.clock.Now().UTC()
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	_, _ = p.w.Write(append(data, '\n')) // one write, so a reader never sees half a line; progress is best effort
}
