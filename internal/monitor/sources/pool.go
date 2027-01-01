package sources

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/nats-io/nats.go"
)

// The review pool over NATS: `pods.list` on the Monitor's login, asked every 60 s. What the reply carries is detail on pods
// the providers already list; their price and count come from the provider rows (see JoinPool), so a pod's cost is counted once.
const (
	poolEvery       = 60 * time.Second
	poolRequestWait = 10 * time.Second
)

// Lease is who holds a pod, and since when.
type Lease struct {
	Plan, Branch string
	SinceS       int64
}

// PoolPod is one pod as the pool service lists it.
type PoolPod struct {
	Name, Provider, Status string
	AgeS, IdleS            int64
	CostPerHour            float64
	Cost                   float64    // dollars so far
	Lease                  *Lease     // nil: not leased
	Kind                   string     // a dev pod's kind; empty for every other pool pod
	Ended                  []EndedUse // the leases already ended on it, oldest first, until its record is written
}

// EndedUse is a lease that has ended on a pod still up: whatever its holder ran, with the lease's whole cost so far.
type EndedUse struct {
	Plan, Branch, Run string
	Cost              float64
	Trial             bool
	Ran               *PodRan   // nil: the holder said nothing
	Seen              time.Time // when this monitor first saw it listed; zero when not known
}

// Pool is one answer of the pool service. NewBox is true when the service's box is not the one the last answer came from: its records
// start afresh with each new box, and nothing of the earlier box's rows is kept.
type Pool struct {
	Box    string
	NewBox bool
	Pods   []PoolPod
	Left   []PoolUse        // ended uses seen listed that the pool no longer lists: kept (see seenKeep) until their pod's record is read
	Failed []FailedProvider // providers the pool could not list, by name ("vast", "runpod"); its other providers' pods are still in Pods
}

// FailedProvider is a provider the pool could not list, with the provider's own words (can be long, several lines).
type FailedProvider struct{ Provider, Error string }

// Requester asks the broker one question; Dial opens one with the login.
type Requester interface {
	Request(subject string, data []byte, wait time.Duration) ([]byte, error)
	Close()
}
type Dial func(broker.Login) (Requester, error)

// PoolDeps are what the pool reading is made of; tests give an in-process broker's dial and a login.
type PoolDeps struct {
	Login func() (broker.Login, error)
	Dial  Dial
	Wait  time.Duration    // how long to wait for the answer; poolRequestWait when zero
	Now   func() time.Time // when an ended use is first seen; the clock when nil
}

// PoolSource asks the pool service for its pods. No login, no broker, no answer, an error reply or a protocol version it does not
// know is "can't tell"; the rows are only the latest answer's.
func PoolSource(d PoolDeps) Source {
	var lastBox string
	seen := seenUses{}
	return Named{N: "pool", L: "Review pool", Do: func() (any, error) {
		pool, err := readPool(d, lastBox)
		if err == nil {
			lastBox = pool.Box
			now := time.Now
			if d.Now != nil {
				now = d.Now
			}
			seen.note(&pool, now())
		} else {
			pool = Pool{Left: seen.remembered()}
		}
		return pool, err
	}}
}

// ask is one request of the broker on the Monitor's login: "can't tell" (an Unavailable, in plain words) when there is no login, no
// broker or no answer. what names the one asked ("the pool", "the pods' reports").
func (d PoolDeps) ask(subject, what string) ([]byte, error) {
	login, err := d.Login()
	if errors.Is(err, broker.ErrNoLogin) {
		return nil, unavailable("no broker login on this PC")
	}
	if err != nil {
		return nil, err
	}
	conn, err := d.Dial(login)
	if errors.Is(err, nats.ErrAuthorization) {
		return nil, unavailableBecause(err.Error(), LoginRefused)
	}
	if err != nil {
		return nil, unavailableBecause(err.Error(), "%s's broker could not be reached", what)
	}
	defer conn.Close()
	wait := d.Wait
	if wait == 0 {
		wait = poolRequestWait
	}
	data, err := conn.Request(subject, []byte(`{"v":1}`), wait)
	if err != nil {
		return nil, unavailableBecause(err.Error(), "%s did not answer", what)
	}
	return data, nil
}

func readPool(d PoolDeps, lastBox string) (Pool, error) {
	data, err := d.ask(pool.SubjectList, "the pool")
	if err != nil {
		return Pool{}, err
	}
	var reply pool.ListReply
	if json.Unmarshal(data, &reply) != nil {
		return Pool{}, unavailable("the pool's answer wasn't understood")
	}
	if reply.Protocol != pool.ProtocolVersion {
		return Pool{}, unavailable("the pool speaks another protocol version")
	}
	if reply.Error != "" {
		return Pool{}, unavailableBecause(reply.Error, "the pool could not list its pods")
	}
	out := Pool{Box: reply.Box, NewBox: lastBox != "" && lastBox != reply.Box, Pods: []PoolPod{}}
	for _, f := range reply.FailedProviders {
		out.Failed = append(out.Failed, FailedProvider{f.Provider, f.Error})
	}
	for _, p := range reply.Pods {
		pod := PoolPod{Kind: p.Kind, Name: p.Name, Provider: p.Provider, Status: p.Status, AgeS: p.AgeS, IdleS: p.IdleS, CostPerHour: p.CostPerHour, Cost: p.Cost}
		if p.Leased != nil {
			pod.Lease = &Lease{p.Leased.Plan, p.Leased.Branch, p.Leased.SinceS}
		}
		for _, e := range p.Ended {
			use := EndedUse{Plan: e.Plan, Branch: e.Branch, Run: e.Run, Cost: e.Cost, Trial: e.Trial}
			if r := e.Ran; r != nil {
				use.Ran = &PodRan{Result: r.Result, Harness: HarnessOf(r.Harness), Model: r.Model, ModelUSD: r.ModelUSD, Route: r.Route}
			}
			pod.Ended = append(pod.Ended, use)
		}
		out.Pods = append(out.Pods, pod)
	}
	return out, nil
}

// PoolRow is one pod of the pool (a review's, an audit's or a session's) as the monitor shows it: the provider's row (Machine) and the
// pool's detail (Detail), joined by name. Either can be missing: the provider's listing without the broker, or a pod the pool still
// lists that the provider no longer does (or whose provider failed).
type PoolRow struct {
	Name    string
	Kind    string // the pod's kind (a review's, a session's, or a trial's): none is ever offered a Remove button (the pool service and the pod's guard remove them)
	Machine *Machine
	Detail  *PoolPod
}

// CostPerHour is what the row adds to the headline: the provider's price only; the pool's own figure is detail, never added.
func (r PoolRow) CostPerHour() float64 {
	if r.Machine == nil {
		return 0
	}
	return r.Machine.CostsPerHour()
}

// JoinPool joins the pool's answer (nil when it can't be told) to the provider rows of the pool's pods (every kind but a landing's) by
// name. Pods of the provider with no answer keep their row without detail. A landing's pod is the CI machine's row, never a pool row.
// names say the kind of a pod the pool lists when no provider row names it.
func JoinPool(machines []Machine, pool *Pool, names PodNames) []PoolRow {
	var rows []PoolRow
	byName := map[string]*PoolRow{}
	for i := range machines {
		if m := machines[i]; !m.Landing() {
			rows = append(rows, PoolRow{Name: m.Name, Kind: m.Kind, Machine: &m})
		}
	}
	for i := range rows {
		byName[rows[i].Name] = &rows[i]
	}
	if pool == nil {
		return rows
	}
	for i := range pool.Pods {
		p := &pool.Pods[i]
		name, known := names.Of(p.Name)
		if known && strings.HasSuffix(name.Kind, "landing") { // the pool lists a landing's pod too; the provider's row of the CI machine already shows it
			continue
		}
		if row, ok := byName[p.Name]; ok {
			row.Detail = p
			continue
		}
		if !known {
			name.Kind = "review" // the pool's own pod, whatever its name begins with
		}
		rows = append(rows, PoolRow{Name: p.Name, Kind: name.Kind, Detail: p})
	}
	return rows
}
