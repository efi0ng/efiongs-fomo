// Package progresslog keeps a plan's progress log: one object for each note, written with a header the writer stamps,
// scanned for secrets before it leaves the machine, and read back in key order. The relay in `cistore serve` and the
// `progress` tool both take their idea of a well-formed note from here.
package progresslog

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"
)

const (
	TextMax = 16 * 1024 // the entry's text, header included
	MsgMax  = 32 * 1024 // the relay's message: the text, JSON-escaped, and the key
	// WordMax is the longest step or role: with the time (13 digits), the random part and three dashes, a name of two
	// such words is 86 characters, inside the 100 the key pattern allows.
	WordMax = 32
)

// KeyPattern is the only key the relay stores: the slug is a plan's name, the name is the sender's own file name.
var KeyPattern = regexp.MustCompile(`^progress/[a-z0-9][a-z0-9-]{0,99}/entries/[A-Za-z0-9][A-Za-z0-9-]{0,99}\.md$`)

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
	wordPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,31}$`)
)

// ValidSlug is whether s is a plan's name as the key allows it.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) }

// Entry is one note of a log, sent as one JSON object {"key","text"}.
type Entry struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Check is the entry in data, or why it is not one; both the relay and the senders apply it.
func Check(data []byte) (e Entry, why string) {
	switch {
	case len(data) > MsgMax:
		return e, "the entry is over 32 KB"
	case json.Unmarshal(data, &e) != nil:
		return e, "the entry is not a JSON object with a key and a text"
	case !KeyPattern.MatchString(e.Key):
		return e, "the key is not progress/<slug>/entries/<name>.md"
	case e.Text == "" || len(e.Text) > TextMax || !utf8.ValidString(e.Text):
		return e, "the text is empty, not UTF-8 or over 16 KB"
	}
	return e, ""
}

// EntryKey is the key of a note written at ms (Unix milliseconds); rand is six hex digits.
func EntryKey(slug string, ms int64, step, role, rand string) string {
	return fmt.Sprintf("progress/%s/entries/%d-%s-%s-%s.md", slug, ms, step, role, rand)
}

// Header is the two lines the writer stamps, and the blank line after them.
func Header(ms int64, step, role, session, harness, model, head string) string {
	stamp := time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
	return fmt.Sprintf("## %s | step %s | %s\nsession %s | harness %s | model %s | head %s\n\n", stamp, step, role, session, harness, model, head)
}
