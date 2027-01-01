// Package sources is every reading the Factory's Monitor makes: the Droplet, the pull requests and merges of each listed project, the day's
// spend, the sweeps, the pods' records and reports, the rented machines and the pod pool. Each reader is a function over injected inputs (a
// network, a clock, a store, a broker), so tests run on recorded answers and no test reaches the network. A reading that could not be made
// says "can't tell" as a value (Result.CantTell), never as an error's text and never as a guess; the full failure goes to the Monitor's log.
package sources

import (
	"errors"
	"fmt"
)

// Result is what one source found: its value, or that it cannot tell. Pending is a source not yet asked.
type Result struct {
	Name, Label string
	Pending     bool
	CantTell    bool
	Absent      bool   // the machine has nothing of this to read (this PC's folders, off Windows): not a failure, and shown nowhere
	Why         string // plain words for the owner, set only for an Unavailable; empty otherwise
	Detail      string // the whole failure, for the log; never shown in the window
	Value       any
	Kept        any // what a source that could not tell still knew, for a figure that needs only that; nil for most
}

// OK is a reading that has a value.
func (r Result) OK() bool { return !r.Pending && !r.CantTell && !r.Absent }

// Value returns the result's value as T when it has one of that type.
func Value[T any](r Result) (T, bool) {
	v, ok := r.Value.(T)
	return v, ok && r.OK()
}

// Unavailable is a failure whose message is plain enough to show as it stands; any other error shows as a bare "can't tell".
type Unavailable struct{ Why string }

func (u *Unavailable) Error() string { return u.Why }

// LoginRefused is the reason of a source whose login was refused, which a line says as it is: asking again will not help.
const LoginRefused = "login refused"

func unavailable(format string, args ...any) error { return &Unavailable{fmt.Sprintf(format, args...)} }

// Source answers one question about one thing.
type Source interface {
	Name() string
	Label() string
	Read() (any, error)
}

// Waker is a source that keeps something between its timed questions (a venv answer) and looks again when woken.
type Waker interface{ Woken() }

// ReadSafely is the source's reading; an error or a panic is "can't tell", so one broken source never takes the monitor down.
func ReadSafely(s Source) (result Result) {
	result = Result{Name: s.Name(), Label: s.Label()}
	defer func() {
		if p := recover(); p != nil {
			result.CantTell, result.Why, result.Detail, result.Value = true, "", fmt.Sprint("panic: ", p), nil
		}
	}()
	value, err := s.Read()
	if err != nil {
		result.Kept = value
	}
	if errors.Is(err, errAbsent) {
		result.Absent = true
		return result
	}
	if err != nil {
		result.CantTell, result.Detail = true, err.Error()
		var u *Unavailable
		if errors.As(err, &u) {
			result.Why = u.Why
		}
		return result
	}
	result.Value = value
	return result
}

var errAbsent = errors.New("not on this machine")

// absentSource stands in for a source that reads something this machine does not have.
type absentSource struct{ Source }

func (absentSource) Read() (any, error) { return nil, errAbsent }

// Absent is s on a machine that has nothing for it to read: it keeps its name and its place among the readings, and always
// answers that there is nothing here.
func Absent(s Source) Source { return absentSource{s} }

// Pending is the result of a source not yet asked.
func Pending(s Source) Result { return Result{Name: s.Name(), Label: s.Label(), Pending: true} }

// Named is a source made of a function.
type Named struct {
	N, L string
	Do   func() (any, error)
	Wake func()
}

func (n Named) Name() string       { return n.N }
func (n Named) Label() string      { return n.L }
func (n Named) Read() (any, error) { return n.Do() }
func (n Named) Woken() {
	if n.Wake != nil {
		n.Wake()
	}
}

// detailed is an Unavailable that also carries the whole failure for the log.
type detailed struct {
	why    *Unavailable
	detail string
}

func (d *detailed) Error() string { return d.why.Why + ": " + d.detail }
func (d *detailed) Unwrap() error { return d.why }

// unavailableBecause is an Unavailable (the plain words) with the failure's own text kept for the log.
func unavailableBecause(detail, format string, args ...any) error {
	return &detailed{&Unavailable{fmt.Sprintf(format, args...)}, detail}
}
