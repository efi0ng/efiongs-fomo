package pool

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// KindLanding is the kind of a pod rented for one landing: always new, never granted again, removed when its lease
// ends. The request that makes one carries its terms (LandingTerms) and the pull request it serves in origin.for.
const KindLanding = "landing"

// LandingTerms are what a landing request asks of its rental. A request makes its own terms; a pointer keeps Sort
// comparable, and a pod that is already rented has none.
type LandingTerms struct {
	MaxPricePerHour  float64  // the most an hour the rental may cost; 0 leaves the project's cap
	Cards            []string // tried before the other allowed cards, in this order
	ExcludeProviders []string // providers the rental leaves out
}

// Landing is the project's place for landings. Optional: without it a landing request is served with a new pod named
// with the pool's prefix and no place kept for it.
type Landing struct {
	Reserve    int    `toml:"reserve"`     // places only landings may take
	NamePrefix string `toml:"name_prefix"` // every landing pod's name starts with it; ends in "-"; no other prefix begins it or is begun by it
}

// reserve is how many places reviews and dev pods may not take.
func (c Config) reserve() int {
	if c.Landing == nil {
		return 0
	}
	return c.Landing.Reserve
}

func (c Config) validateLanding() error {
	l := c.Landing
	if !prefixRe.MatchString(l.NamePrefix) {
		return errors.New(`landing.name_prefix is needed: letters, digits, _ and -, ending in "-"`)
	}
	others := []string{c.Prefix}
	if c.Dev != nil {
		others = append(others, c.Dev.NamePrefix)
	}
	for _, o := range others {
		if strings.HasPrefix(l.NamePrefix, o) || strings.HasPrefix(o, l.NamePrefix) {
			return fmt.Errorf("landing.name_prefix %q and prefix %q must not begin one another", l.NamePrefix, o)
		}
	}
	if l.Reserve <= 0 || l.Reserve >= c.MaxPods {
		return fmt.Errorf("landing.reserve is needed and must be above 0 and below max_pods (%d)", c.MaxPods)
	}
	if c.Dev != nil && l.Reserve+c.Dev.KeepFree >= c.MaxPods {
		return fmt.Errorf("landing.reserve and dev.keep_free must leave room for a dev pod below max_pods (%d)", c.MaxPods)
	}
	return nil
}

// validTerms reports whether a landing request's numbers are usable.
func validTerms(t LandingTerms) bool {
	return t.MaxPricePerHour >= 0 && !math.IsInf(t.MaxPricePerHour, 0)
}

func (p *pod) landing() bool { return p.Kind == KindLanding }

// LeavesOut is whether the request asks for providers named so to be left out of its rental.
func (s Sort) LeavesOut(provider string) bool {
	return s.Terms != nil && slices.Contains(s.Terms.ExcludeProviders, provider)
}

// rentsCPU is whether the pool has CPU pods and a provider the request does not leave out rents them.
func (p *Pool) rentsCPU(s Sort) bool {
	s.CPU = true
	return p.cfg.CPU != nil && slices.ContainsFunc(p.providers, func(prov Provider) bool { return prov.Rents(s) && !s.LeavesOut(prov.Name()) })
}

// landingFor names what a landing serves: a pull request of one repository ("PR #N" alone is many repositories').
type landingFor struct{ repository, pr string }

// lostFail is a landing rental's failure whose request had gone, kept for the same pull request's next request.
type lostFail struct {
	outcome outcome
	at      time.Time
}

// lostFailKeep is how long it waits: a caller asking in rounds is back within seconds.
const lostFailKeep = 2 * time.Minute

// orphanLocked is the landing pod of the request's repository and pull request that no request waits for any more (its round ended, or
// its caller came back): a rental under way or a ready pod of the request's kind, image and credential, never one granted
// before. The next
// request takes it over, as a review's next round finds the pod it started.
func (p *Pool) orphanLocked(w *waiter, owned map[string]bool) *pod {
	forPR := normalOrigin(w.req.Origin).For
	var found *pod
	for _, pd := range p.pods {
		if pd.landing() && pd.For == forPR && pd.Repository == w.repository && pd.Image == w.sort.Image && pd.Registry == w.sort.Registry && pd.CPU == w.sort.CPU && pd.RAMGB == w.sort.RAMGB && !owned[pd.Name] && !pd.Removing && pd.Lease == "" && pd.LastLease == "" && len(pd.Uses) == 0 &&
			(found == nil || pd.Started.Before(found.Started)) {
			found = pd
		}
	}
	return found
}

// dispatchLandingsLocked serves the waiting landing requests before any other: it gives each the pod rented for its
// pull request that nobody waits for (a rental under way at the end of its last round), grants each the pod rented for it
// once that is ready, starts a rental for each that has none while there is room, makes room by removing an idle review
// pod for each that has none (once: a rental that is under way, or a pod being removed, is counted), and removes a
// landing pod no request has taken for a minute.
func (p *Pool) dispatchLandingsLocked() {
	now := p.now()
	owned := map[string]bool{}
	for _, w := range p.waiters {
		if w.sort.Landing && w.pod != "" {
			owned[w.pod] = true
		}
	}
	for _, w := range p.waiters {
		if w.sort.Landing && w.pod == "" {
			if pd := p.orphanLocked(w, owned); pd != nil {
				w.pod, owned[pd.Name] = pd.Name, true
			}
		}
	}
	kept := make([]*waiter, 0, len(p.waiters))
	for _, w := range p.waiters {
		if w.sort.Landing && w.pod != "" {
			if pd := p.pods[w.pod]; pd != nil && p.availableLocked(pd) {
				p.grantLocked(w, pd)
				continue
			}
		}
		kept = append(kept, w)
	}
	p.waiters = kept
	for _, w := range p.waiters {
		if w.sort.Landing && w.pod == "" && p.roomLocked(w.sort) > 0 {
			if name := p.startRentalLocked(w.sort, w); name != "" {
				owned[name] = true
			}
		}
	}
	for need := p.unservedLandingsLocked() - p.removingLocked(); need > 0 && p.evictIdleLocked(func(*pod) bool { return true }); need-- {
	}
	for _, pd := range p.pods { // its request gave up, or the pool restarted: nobody has taken it
		if pd.landing() && pd.ready && !pd.Removing && pd.Lease == "" && !owned[pd.Name] && !p.downLocked(pd.Provider) &&
			now.Sub(pd.IdleSince) >= devUnclaimed {
			pd.Removing, pd.Reason = true, firstOf(pd.Reason, WhyUnclaimed)
			p.savePod(pd)
			p.removeAsyncLocked(pd.Name, WhyUnclaimed)
		}
	}
}

// unservedLandingsLocked is how many waiting landing requests have no pod being rented yet.
func (p *Pool) unservedLandingsLocked() int {
	n := 0
	for _, w := range p.waiters {
		if w.sort.Landing && w.pod == "" {
			n++
		}
	}
	return n
}

// removingLocked is how many pods are marked for removal: each frees a place when it goes.
func (p *Pool) removingLocked() int {
	n := 0
	for _, pd := range p.pods {
		if pd.Removing {
			n++
		}
	}
	return n
}

// idleReviewsLocked is the idle pods that may be removed to make room, the longest idle first.
func (p *Pool) idleReviewsLocked() []*pod {
	var idle []*pod
	for _, pd := range p.pods {
		if !pd.dev() && p.grantableLocked(pd) {
			idle = append(idle, pd)
		}
	}
	sort.Slice(idle, func(i, j int) bool {
		if !idle[i].IdleSince.Equal(idle[j].IdleSince) {
			return idle[i].IdleSince.Before(idle[j].IdleSince)
		}
		return idle[i].Name < idle[j].Name
	})
	return idle
}

// landingSupplyLocked is the places a new landing request may count on: free ones, and those of idle or leaving pods.
func (p *Pool) landingSupplyLocked() int {
	return p.roomLocked(Sort{Landing: true}) + len(p.idleReviewsLocked()) + p.removingLocked()
}

// evictIdleLocked removes the review pod idle longest of those that may go, so another pod can be rented in its place;
// false when none is idle.
func (p *Pool) evictIdleLocked(may func(*pod) bool) bool {
	idle := slices.DeleteFunc(p.idleReviewsLocked(), func(pd *pod) bool { return !may(pd) })
	if len(idle) == 0 {
		return false
	}
	pd := idle[0]
	pd.Removing, pd.Reason = true, WhyMadeRoom
	p.savePod(pd)
	p.removeAsyncLocked(pd.Name, WhyMadeRoom)
	return true
}
