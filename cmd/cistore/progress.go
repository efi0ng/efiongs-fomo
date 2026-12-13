package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/nats-io/nats.go"
)

// A progress entry is one note of a plan's log, sent as one JSON object {"key","text"}. The relay stores the text, once, at
// <folder_prefix>/<key>, and only for a key of the form progress/<slug>/entries/<name>.md: nothing else in the bucket can
// be reached through it, and an entry never replaces another.
const (
	subjectJobProgress = "cistore.job.*.progress"
	progressTextMax    = 16 * 1024 // the entry's text
	progressMsgMax     = 32 * 1024 // the message: the text, JSON-escaped, and the key
)

// The slug is a plan's name; the name is the sender's own file name (a time, a step, a role and a random part).
var progressKeyRe = regexp.MustCompile(`^progress/[a-z0-9][a-z0-9-]{0,99}/entries/[A-Za-z0-9][A-Za-z0-9-]{0,99}\.md$`)

type progressEntry struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// checkProgress is the entry in data, or why it is not one; both the relay and the client command apply it.
func checkProgress(data []byte) (e progressEntry, why string) {
	switch {
	case len(data) > progressMsgMax:
		return e, "the entry is over 32 KB"
	case json.Unmarshal(data, &e) != nil:
		return e, "the entry is not a JSON object with a key and a text"
	case !progressKeyRe.MatchString(e.Key):
		return e, "the key is not progress/<slug>/entries/<name>.md"
	case e.Text == "" || len(e.Text) > progressTextMax || !utf8.ValidString(e.Text):
		return e, "the text is empty, not UTF-8 or over 16 KB"
	}
	return e, ""
}

// progress stores a job's entry. The job is the id in the subject: the broker lets a token's holder publish only its own
// subject, and serve's list of issued tokens, which a restart empties, plays no part. The reply is ok only once the
// object is stored (or an identical one already was: a retry after a lost reply).
func (s *jobServer) progress(msg *nats.Msg) {
	parts := strings.Split(msg.Subject, ".")
	if len(parts) != 4 || !validID(parts[2]) {
		s.respond(msg, refusal("not a job subject"))
		return
	}
	why := "progress is not enabled here"
	if s.progressOn {
		var e progressEntry
		if e, why = checkProgress(msg.Data); why == "" {
			why = s.storeProgress(e)
		}
	}
	if why != "" {
		s.logf("progress refused for job %q: %s", parts[2], why)
		s.respond(msg, refusal("%s", why))
		return
	}
	s.respond(msg, reply{OK: true})
}

// storeProgress puts the entry in the bucket, or says why not.
func (s *jobServer) storeProgress(e progressEntry) string {
	b, err := s.bucket()
	if err != nil {
		return "the bucket is not reachable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), callLimit)
	defer cancel()
	existing, err := putOnce(ctx, b, s.prefix+"/"+e.Key, []byte(e.Text))
	switch sum := sha256.Sum256([]byte(e.Text)); {
	case err != nil:
		return "the entry could not be stored"
	case existing != nil && existing.SHA256 != hex.EncodeToString(sum[:]):
		return "an entry is stored under this key already"
	}
	return ""
}
