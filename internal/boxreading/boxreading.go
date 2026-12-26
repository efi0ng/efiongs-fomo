// Package boxreading is a box's health reading as it travels over the central broker: the subjects each kind of box
// publishes on, and what `cistore serve` accepts and keeps of a message. A product box runs a product's code as root, so
// nothing it sends is kept as received: the figures and times are checked and the text is cut and cleaned.
package boxreading

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

// The central Droplet's subject and a product box's are apart by a whole token, so no box name can be read as the
// central Droplet.
const (
	SubjectCentral  = "cistore.reading.central"
	productPrefix   = "cistore.reading.product."
	SubjectProducts = productPrefix + "*"
)

// SubjectProduct is the subject the product box's own reading goes on.
func SubjectProduct(box string) string { return productPrefix + box }

// ProductOf is the product box a reading's subject names, "" for the central Droplet's and for any other subject.
func ProductOf(subject string) string {
	box, _ := strings.CutPrefix(subject, productPrefix)
	if box == subject {
		return ""
	}
	return box
}

const (
	// MaxMessage is the longest message that is read as a reading.
	MaxMessage = 4 * 1024
	textMax    = 32 // the characters of a process's or a user's name that are kept
	topMax     = 3
	figureMax  = 1 << 30 // MB: a petabyte
	cpusMax    = 1 << 16
	loadMax    = 1e6
)

// Process is one of the processes using the most memory.
type Process struct {
	Name string `json:"name"`
	User string `json:"user"`
	MB   int64  `json:"mb"`
}

// Reading is one reading, with the keys of the line `ci-box memory` prints. The pressure figures are nil on a box with no
// pressure file.
type Reading struct {
	T              int64     `json:"t"`
	MemTotalMB     int64     `json:"mem_total_mb"`
	MemAvailableMB int64     `json:"mem_available_mb"`
	SwapTotalMB    int64     `json:"swap_total_mb"`
	SwapFreeMB     int64     `json:"swap_free_mb"`
	Load1          float64   `json:"load1"`
	CPUs           int       `json:"cpus"`
	PSIAvg10       *float64  `json:"psi_some_avg10"`
	PSIAvg60       *float64  `json:"psi_some_avg60"`
	Top            []Process `json:"top"`
}

// core are the figures a reading cannot be without: one missing is not read as zero.
var core = []string{"t", "mem_total_mb", "mem_available_mb", "swap_total_mb", "swap_free_mb", "load1", "cpus"}

var errNotAReading = errors.New("the message is not a reading")

// Parse is the reading in data, bounded: its error is fixed words that hold nothing of the message.
func Parse(data []byte) (Reading, error) {
	if len(data) > MaxMessage {
		return Reading{}, errors.New("the message is over 4 KB")
	}
	var r Reading
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &r) != nil || json.Unmarshal(data, &fields) != nil {
		return Reading{}, errNotAReading
	}
	for _, key := range core {
		if v, has := fields[key]; !has || string(v) == "null" {
			return Reading{}, errNotAReading
		}
	}
	within := func(v, most int64) bool { return v >= 0 && v <= most }
	pressure := func(v *float64) bool { return v == nil || *v >= 0 && *v <= 100 }
	if r.T <= 0 || r.MemTotalMB <= 0 || !within(r.MemTotalMB, figureMax) || !within(r.MemAvailableMB, r.MemTotalMB) ||
		!within(r.SwapTotalMB, figureMax) || !within(r.SwapFreeMB, r.SwapTotalMB) ||
		r.CPUs <= 0 || r.CPUs > cpusMax || r.Load1 < 0 || r.Load1 > loadMax || !pressure(r.PSIAvg10) || !pressure(r.PSIAvg60) {
		return Reading{}, errNotAReading
	}
	top := []Process{}
	for _, p := range r.Top[:min(topMax, len(r.Top))] {
		if !within(p.MB, figureMax) {
			return Reading{}, errNotAReading
		}
		top = append(top, Process{Name: clean(p.Name), User: clean(p.User), MB: p.MB})
	}
	r.Top = top
	return r, nil
}

// clean keeps the first textMax printable characters: no control character, line or paragraph break, or invisible
// format character.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		if n == textMax {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
