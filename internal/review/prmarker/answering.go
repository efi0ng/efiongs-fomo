package prmarker

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// Answering is the answering service's side of the exchange on a pull request. Its comments carry the service's own
// login and are the only ones that answer (a started note, a "not run" note); only a session's login makes a request;
// the cost marker, the result, counts from either. The pull request is the only memory: nothing is kept in a process.
type Answering struct {
	Name     string   // the marker's name
	Service  string   // the answering App's own bot login
	Sessions []string // the sessions' logins: every login of the repository's review settings but the service's
}

// Marker is the marker for reading and writing the exchange's texts: every login of the exchange counts for a result.
func (a Answering) Marker() Marker {
	return Marker{Name: a.Name, Logins: append(slices.Clone(a.Sessions), a.Service)}
}

// Request is one request on a pull request: by a session, for a full head, with what the service has said after it.
type Request struct {
	ID   int64 // the request comment's own id: what a refusal and a started check name
	At   time.Time
	Plan string // as the request gave it: not yet known to be a plan key
	Head string
	// Started: a started note for this head came after the request. Answered: a "not run" note that names it (or none)
	// or a result for this head came after it.
	Started, Answered bool
}

// Requests is every request in comments (oldest first) with whether its head was started and answered after it. A later
// request for a head is its own: a note before it does not count for it, and a "not run" note that names an earlier
// request does not answer it.
func (a Answering) Requests(comments []githubapp.Comment) []Request {
	var found []Request
	for _, c := range comments {
		if r, ok := a.request(c); ok {
			found = append(found, r)
			continue
		}
		for _, kind := range []string{"started", "notrun", ""} {
			head, own, ok := a.note(c, kind)
			if !ok {
				continue
			}
			for i := range found {
				if found[i].Head == head && (own == 0 || own == found[i].ID) {
					found[i].Started = found[i].Started || kind == "started"
					found[i].Answered = found[i].Answered || kind != "started"
				}
			}
		}
	}
	return found
}

// request is the request c makes: by a session, with a marker that names a full head.
func (a Answering) request(c githubapp.Comment) (Request, bool) {
	raw, ok := fieldsBy(c, a.Name+"-request", a.Sessions)
	if !ok {
		return Request{}, false
	}
	var f map[string]any
	if json.Unmarshal(raw, &f) != nil {
		return Request{}, false
	}
	head, _ := f["head"].(string)
	if !ValidHead(head) {
		return Request{}, false
	}
	plan, _ := f["plan"].(string)
	return Request{ID: c.ID, At: c.CreatedAt, Plan: plan, Head: head}, true
}

// note is the head of the started note, "not run" note or (kind "") result in c, and the request a "not run" note names
// (0: none).
func (a Answering) note(c githubapp.Comment, kind string) (head string, request int64, ok bool) {
	name, logins := a.Name+"-"+kind, []string{a.Service}
	if kind == "" {
		name, logins = a.Name, a.Marker().Logins
	}
	raw, ok := fieldsBy(c, name, logins)
	if !ok {
		return "", 0, false
	}
	var f map[string]any
	if json.Unmarshal(raw, &f) != nil {
		return "", 0, false
	}
	head, ok = f["head"].(string)
	if !ok {
		return "", 0, false
	}
	if n, isNumber := f["request"].(float64); kind == "notrun" && isNumber {
		request = int64(n)
	}
	return head, request, true
}

// Started says a started note of the head is on the pull request: the head's one run is used.
func (a Answering) Started(comments []githubapp.Comment, head string) bool {
	return a.has(comments, "started", head)
}

// HasResult says a result (the cost marker) of the head is on the pull request.
func (a Answering) HasResult(comments []githubapp.Comment, head string) bool {
	return a.has(comments, "", head)
}

func (a Answering) has(comments []githubapp.Comment, kind, head string) bool {
	for _, c := range comments {
		if h, _, ok := a.note(c, kind); ok && h == head {
			return true
		}
	}
	return false
}
