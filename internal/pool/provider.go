package pool

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNoStock is what a provider's Rent wraps when no pod was made because no allowed card or CPU flavour is on offer: nothing was rented
// and nothing was paid, so the pool does not count it as a failed rental.
var ErrNoStock = errors.New("no stock")

// ErrNoSize is the ErrNoStock of a CPU pod whose size no allowed flavour gives, in stock or not.
var ErrNoSize = fmt.Errorf("%w: no allowed CPU flavour gives the size", ErrNoStock)

// Machine is a rented pod as the provider gives it: where to reach it and its price.
type Machine struct {
	Address      string  `json:"address"`
	Port         int     `json:"port"`
	User         string  `json:"user"`
	HostKey      string  `json:"host_key"`
	PricePerHour float64 `json:"price_per_hour"`
	Card         string  `json:"card,omitempty"` // the card the pod was rented with, when the provider says
	// RunningAt is when the provider reported the pod running, before the wait for it to be reachable; zero when unknown.
	RunningAt time.Time `json:"running_at,omitzero"`
}

// Provider rents pods, one provider each. Its errors and logs must never carry a key.
type Provider interface {
	Name() string
	// Rents is whether the provider rents that sort of pod. The pool asks only providers that do.
	Rents(s Sort) bool
	// Rent makes a pod called name (with the prefix of its sort) and returns it once it can be reached.
	Rent(ctx context.Context, name string, s Sort) (Machine, error)
	// List is the names of the provider's pods; the pool removes only those with its prefixes.
	List(ctx context.Context) ([]string, error)
	// Inspect is a listed pod as the provider gives it, and when it was rented. It is what the pool records of a dev pod
	// it finds with no record; the host key is empty when the pod does not answer.
	Inspect(ctx context.Context, name string) (Machine, time.Time, error)
	Remove(ctx context.Context, name string) error
	// Mark writes the pod's lease marker carrying the lease's expiry (called again to renew it); Unmark removes it.
	Mark(ctx context.Context, name string, m Machine, expires time.Time) error
	Unmark(ctx context.Context, name string, m Machine) error
}
