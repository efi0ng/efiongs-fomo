// Package landingstage turns the daemon's landing.json record (a merge run's stage, how far through the tests it is, when the run
// and the stage began) into the words the Monitor shows. It reads the format the Factory's landing job writes: `stage`, `progress`,
// `started` and `stage_started`; a record with no stage gives no words.
package landingstage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Waiting starts the stage of a run waiting for a GPU card; its minutes are worked out when read, from stage_started.
const Waiting = "waiting for "

// Record is landing.json: numbers stay json.Number so an integer percent can be told from a float.
type Record map[string]any

// Decode reads a record; anything that is not a JSON object is an error.
func Decode(data []byte) (Record, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var rec Record
	if err := dec.Decode(&rec); err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, errors.New("not a record")
	}
	return rec, nil
}

// ParseTime reads an ISO time with its offset (the only kind the daemon writes); a time without one cannot be compared with
// now, so it is not a time here.
func ParseTime(text string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339Nano, text)
	return at, err == nil
}

var wholeNumber = regexp.MustCompile(`^-?\d+$`)

// ElapsedWords is "under 1 min", "7 min" or "1 h 16 min".
func ElapsedWords(d time.Duration) string {
	minutes := int(d / time.Minute)
	switch {
	case minutes >= 60:
		return fmt.Sprintf("%d h %02d min", minutes/60, minutes%60)
	case minutes > 0:
		return fmt.Sprintf("%d min", minutes)
	}
	return "under 1 min"
}

func since(rec Record, key string, now time.Time) (time.Duration, bool) {
	text, _ := rec[key].(string)
	at, ok := ParseTime(text)
	if !ok {
		return 0, false
	}
	return max(0, now.Sub(at)), true
}

// StepWords is "running the tests, 45% · 6 min": the stage, how far through the tests, and the time since the run started. The
// minutes of a wait come from stage_started (and only the waiting stage has them); a clock behind the record is clamped to zero.
// A record with no stage (an older one, or a run by hand) gives no words.
func StepWords(rec Record, now time.Time) string {
	stage, _ := rec["stage"].(string)
	if stage == "" {
		return ""
	}
	words := stage
	if n, ok := rec["progress"].(json.Number); ok && wholeNumber.MatchString(n.String()) {
		words = fmt.Sprintf("%s, %s%%", stage, n)
	}
	if strings.HasPrefix(stage, Waiting) {
		if d, ok := since(rec, "stage_started", now); ok {
			words += " (" + ElapsedWords(d) + ")"
		}
	}
	if d, ok := since(rec, "started", now); ok {
		return words + " · " + ElapsedWords(d)
	}
	return words
}
