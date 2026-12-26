package main

import (
	"slices"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
)

// Each box sends its health reading about every minute. serve keeps an hour of each in memory, one for each minute, and
// gives them in the cistore.reports answer.
const (
	readingLife  = 60 * time.Minute
	readingAhead = 2 * time.Minute // a box's clock further ahead than this is wrong
)

// readingsAMinute is what one box's messages are read up to in a minute of serve's clock; it sends about one. A variable
// for the tests that send an hour at once.
var readingsAMinute = 10

// intake counts one box's messages in one minute.
type intake struct {
	minute int64
	n      int
}

// boxReadings are one box's kept readings by the minute of their own time.
type boxReadings map[int64]boxreading.Reading

// boxesReply is the readings in the cistore.reports answer. ListeningS tells a reader whether serve has listened long
// enough for a box with none to be silent.
type boxesReply struct {
	ListeningS int64                           `json:"listening_s"`
	Central    []boxreading.Reading            `json:"central"`
	Products   map[string][]boxreading.Reading `json:"products"`
}

// reading keeps a box's reading. Which box it is comes from the subject, which the broker lets only that box's login
// publish, never from the message.
func (s *jobServer) reading(msg *nats.Msg) {
	box := boxreading.ProductOf(msg.Subject)
	if !s.admit(box, msg.Subject) {
		return
	}
	r, err := boxreading.Parse(msg.Data)
	why := ""
	if err != nil {
		why = err.Error()
	} else {
		why = s.keep(box, r)
	}
	if why != "" {
		s.logf("reading refused on %s: %s", msg.Subject, why)
		s.respond(msg, refusal("%s", why))
		return
	}
	s.respond(msg, reply{OK: true})
}

// admit is whether the box's message is read. A product's code runs on its box and may send without end: past the limit
// a message is neither read nor answered, and one line a minute says so.
func (s *jobServer) admit(box, subject string) bool {
	s.mu.Lock()
	minute := s.now().Unix() / 60
	in := s.intakes[box]
	if in.minute != minute {
		in = intake{minute: minute}
	}
	in.n++
	s.intakes[box] = in
	s.mu.Unlock()
	if in.n == readingsAMinute+1 {
		s.logf("over %d readings in a minute on %s: the rest of the minute's are not read", readingsAMinute, subject)
	}
	return in.n <= readingsAMinute
}

// keep stores r for the box ("" is the central Droplet), or says why not. The newest reading of a minute wins.
func (s *jobServer) keep(box string, r boxreading.Reading) (why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	switch {
	case r.T < now.Add(-readingLife).Unix():
		return "the reading is over 60 minutes old"
	case r.T > now.Add(readingAhead).Unix():
		return "the reading is over 2 minutes ahead of this box's clock"
	}
	s.pruneReadings()
	kept := s.readings[box]
	if kept == nil {
		kept = boxReadings{}
		s.readings[box] = kept
	}
	if have, ok := kept[r.T/60]; !ok || r.T >= have.T {
		kept[r.T/60] = r
	}
	return ""
}

// pruneReadings is called with s.mu held.
func (s *jobServer) pruneReadings() {
	oldest := s.now().Add(-readingLife).Unix()
	for box, kept := range s.readings {
		for minute, r := range kept {
			if r.T < oldest {
				delete(kept, minute)
			}
		}
		if len(kept) == 0 {
			delete(s.readings, box)
		}
	}
}

// boxes is the kept readings, each box's oldest first. It is called with s.mu held.
func (s *jobServer) boxes() boxesReply {
	s.pruneReadings()
	out := boxesReply{ListeningS: int64(s.now().Sub(s.listening).Seconds()), Central: []boxreading.Reading{}, Products: map[string][]boxreading.Reading{}}
	for box, kept := range s.readings {
		var list []boxreading.Reading
		for _, r := range kept {
			list = append(list, r)
		}
		slices.SortFunc(list, func(a, b boxreading.Reading) int { return int(a.T - b.T) })
		if box == "" {
			out.Central = list
		} else {
			out.Products[box] = list
		}
	}
	return out
}
