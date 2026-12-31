package pool

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// waiter is a request that has not been granted yet.
type waiter struct {
	req  RequestIn
	sort Sort
	// repository is the request's, normalised; own is the same when the pod has its image, else empty.
	repository, own string
	deadline        time.Time
	pod             string       // a landing request: the pod being rented for it, once one is
	done            chan outcome // holds the one outcome
}

// outcome is either a reply that ends the request, or a grant (the lease id and its hash).
type outcome struct {
	reply Reply
	id    string
	hash  string
}

func noPod(format string, args ...any) outcome {
	r := refuse(format, args...)
	r.NoPod = true
	return outcome{reply: r}
}

// Ticket is a request that has been queued.
type Ticket struct {
	p *Pool
	w *waiter
}

// Request queues a request and waits for its answer: a pod, or "no pod" past the wait limit.
func (p *Pool) Request(ctx context.Context, in RequestIn) Reply { return p.Enqueue(in).Wait(ctx) }

// Enqueue queues a request at once: requests are granted in the order they were enqueued.
func (p *Pool) Enqueue(in RequestIn) *Ticket {
	w := &waiter{req: in, done: make(chan outcome, 1), sort: Sort{Dev: in.Kind == KindDev, CPU: in.CPU}}
	w.repository = oneLine(RepositoryName(in.Repository), 2*textMax)
	table := p.cfg.repository(w.repository)
	// The image and its credential are on the sort before any provider is asked whether it rents it.
	var own bool
	if w.sort.Image, w.sort.Registry, own = p.cfg.imageFor(table, w.sort.Dev); own {
		w.own = w.repository
	}
	if in.Kind == KindLanding {
		w.sort.Landing = true
		w.sort.Terms = &LandingTerms{MaxPricePerHour: in.MaxPricePerHour, Cards: in.Cards, ExcludeProviders: in.ExcludeProviders}
		// Where the pool can rent this request no CPU pod, it gets a card pod; the grant says which it is.
		w.sort.CPU = in.CPU && p.rentsCPU(w.sort)
	}
	if in.Kind == "" && table != nil && table.ReviewCPU {
		w.sort.CPU = true
	}
	if w.sort.CPU && table != nil {
		w.sort.RAMGB = int(table.CPURAMGB)
	}
	t := &Ticket{p, w}
	switch {
	case versionError(in.V) != "":
		w.done <- outcome{reply: refuse("%s", versionError(in.V))}
	case in.Plan == "" || in.Branch == "" || in.WaitS <= 0:
		w.done <- outcome{reply: refuse("a request needs a plan, a branch and a wait_s above 0")}
	case in.Kind != "" && in.Kind != KindDev && in.Kind != KindLanding:
		w.done <- outcome{reply: refuse("kind is %q, %q or left out", KindDev, KindLanding)}
	case w.sort.Landing && (!validTerms(*w.sort.Terms) || normalOrigin(in.Origin).For == ""):
		w.done <- outcome{reply: refuse("a landing request needs origin.for and a price that is not negative")}
	case w.sort.Dev && p.cfg.Dev == nil:
		w.done <- outcome{reply: refuse("this pool rents no dev pods")}
	case w.sort.CPU && p.cfg.CPU == nil:
		w.done <- outcome{reply: refuse("this pool rents no CPU pods")}
	default:
		if table != nil && !w.sort.Landing {
			w.sort.Repository = w.repository
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		// A dev pod needs a provider that carries a credential whether or not it has one, so it is answered as before.
		if w.sort.Registry != "" && !w.sort.Dev && !slices.ContainsFunc(p.providers, func(prov Provider) bool { return prov.Rents(w.sort) }) {
			w.done <- outcome{reply: refuse("no provider of this pool can rent a pod with a registry credential, which the image of repository %s needs (registry_id)", w.repository)}
			return t
		}
		if w.sort.Landing {
			if left := p.leftOutLocked(w.sort); left != "" {
				w.done <- outcome{reply: refuse("every provider that rents a landing pod is left out of this request (%s)", left)}
				return t
			}
			key := landingFor{w.repository, normalOrigin(in.Origin).For}
			if o, ok := p.lostFails[key]; ok { // its rental failed between two rounds
				delete(p.lostFails, key)
				w.done <- o.outcome
				return t
			}
		}
		if (in.RefuseIfFull || w.sort.Dev) && !p.canServeLocked(w.sort) {
			o := noPod("no pod is free and the pool is at its limit of %d%s", p.cfg.MaxPods, p.downNoteLocked())
			if w.sort.Landing {
				o = noPod("no place is free for a landing%s", p.downNoteLocked())
			}
			if w.sort.Dev {
				o = noPod("no dev pod is free and the pool is at its limit (%d pods, %d of them dev)%s", p.cfg.MaxPods, p.cfg.devLimit(), p.downNoteLocked())
			}
			o.reply.Full = true
			w.done <- o
			return t
		}
		w.deadline = p.now().Add(time.Duration(in.WaitS) * time.Second)
		p.waiters = append(p.waiters, w)
		p.dispatchLocked()
	}
	return t
}

// Wait returns the grant, or why there is none. A caller that gives up (ctx) leaves nothing held.
func (t *Ticket) Wait(ctx context.Context) Reply {
	select {
	case o := <-t.w.done:
		return t.p.answer(ctx, o)
	case <-ctx.Done():
		t.p.abandon(t.w)
		return refuse("the request was canceled")
	}
}

func (p *Pool) abandon(w *waiter) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, queued := range p.waiters {
		if queued == w {
			p.waiters = append(p.waiters[:i], p.waiters[i+1:]...)
			return
		}
	}
	select { // already answered: a grant nobody will read is released, and a dev pod with it is removed
	case o := <-w.done:
		if l := p.leases[o.hash]; l != nil {
			p.endLeaseLocked(o.hash, p.now())
			if pd := p.pods[l.Pod]; pd != nil && (pd.dev() || pd.landing()) {
				p.removeAsyncLocked(pd.Name, WhyUnclaimed)
			}
		}
	default:
	}
}

// answer completes a grant: the pod's marker is written before the holder hears of it.
func (p *Pool) answer(ctx context.Context, o outcome) Reply {
	if o.hash == "" {
		return o.reply
	}
	p.mu.Lock()
	l := p.leases[o.hash]
	pd := p.pods[l.Pod]
	prov, machine, expires := p.byName[pd.Provider], pd.Machine, l.Expires
	p.mu.Unlock()
	if err := prov.Mark(ctx, pd.Name, machine, expires); err != nil {
		p.log.Error("cannot mark a pod; removing it", "pod", pd.Name, "err", err)
		p.mu.Lock()
		pd.Removing = true
		pd.Reason = firstOf(pd.Reason, WhyNotPrepared)
		p.endLeaseLocked(o.hash, p.now())
		p.mu.Unlock()
		p.removePod(ctx, pd.Name, WhyNotPrepared)
		return refuse("the pod could not be prepared; ask again")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.leaseReply(o.hash, l)
	r.Lease = o.id
	return r
}

// dispatchLocked grants idle pods to the oldest waiters of their sort, then rents for the waiters still without one.
func (p *Pool) dispatchLocked() {
	p.dispatchLandingsLocked()
	kept := make([]*waiter, 0, len(p.waiters))
	for _, w := range p.waiters {
		if w.sort.Landing {
			kept = append(kept, w)
			continue
		}
		if pd := p.oldestIdleLocked(w.sort); pd != nil {
			p.grantLocked(w, pd)
			continue
		}
		kept = append(kept, w)
	}
	p.waiters = kept
	waiting, starting := map[Sort]int{}, map[Sort]int{}
	var order []Sort
	for _, w := range p.waiters {
		if w.sort.Landing {
			continue
		}
		if waiting[w.sort] == 0 {
			order = append(order, w.sort)
		}
		waiting[w.sort]++
	}
	for _, pd := range p.pods {
		if !pd.ready {
			starting[pd.sort()]++
		}
	}
	// Removals in flight that no landing waits for will free places for these.
	leaving := p.removingLocked() - p.unservedLandingsLocked()
	for _, s := range order {
		need := waiting[s] - starting[s]
		for ; need > 0 && p.roomLocked(s) > 0; need-- {
			if p.startRentalLocked(s, nil) == "" {
				return
			}
		}
		// A review with no free place never waits out idle pods it cannot use: one is removed for it, once.
		for ; !s.Dev && need > 0; need-- {
			if leaving > 0 {
				leaving--
				continue
			}
			if !p.evictIdleLocked(func(pd *pod) bool { return pd.sort() != s }) {
				break
			}
		}
	}
}

// roomLocked is how many more pods of that sort may be rented: under max_pods (less the places still kept for landings,
// but for a landing), and for a dev pod under the dev limit.
func (p *Pool) roomLocked(s Sort) int {
	room := p.cfg.MaxPods - len(p.pods)
	if !s.Landing {
		held := 0 // a landing pod in a place kept for landings fills it: it is not kept free as well
		for _, pd := range p.pods {
			if pd.landing() {
				held++
			}
		}
		room -= max(0, p.cfg.reserve()-held)
	}
	if s.Dev {
		dev := 0
		for _, pd := range p.pods {
			if pd.dev() {
				dev++
			}
		}
		room = min(room, p.cfg.devLimit()-dev)
	}
	return max(0, room)
}

// availableLocked is whether a pod is ready for a holder: ready, not marked for removal, unleased, one the pool rented
// (not one it found) and at a provider that is not down.
func (p *Pool) availableLocked(pd *pod) bool {
	return pd.ready && !pd.Removing && pd.Lease == "" && !pd.Found && !p.downLocked(pd.Provider)
}

// grantableLocked is whether an idle pod may go to a request. A dev pod's lease ending marks it for removal, so a dev pod
// is granted once; a landing pod is granted only to the request it was rented for (dispatchLandingsLocked), never idle.
func (p *Pool) grantableLocked(pd *pod) bool { return p.availableLocked(pd) && !pd.landing() }

// canServeLocked is whether one more request of that sort, behind those already waiting, gets a pod without waiting for
// a release: an idle pod of its sort, a rental of its sort under way (a caller asking again in rounds finds the pod it
// started), room to rent one, or for a review a pod it cannot use that is idle or being removed to make room.
func (p *Pool) canServeLocked(s Sort) bool {
	if s.Landing {
		return p.landingSupplyLocked() > p.unservedLandingsLocked()
	}
	supply, waiting := p.roomLocked(s), 0
	for _, w := range p.waiters {
		if w.sort == s {
			waiting++
		}
	}
	for _, pd := range p.pods {
		unusable := !s.Dev && !pd.dev() && !pd.landing() && pd.sort() != s &&
			(p.grantableLocked(pd) || (pd.Removing && pd.Reason == WhyMadeRoom))
		if (pd.sort() == s && (!pd.ready || p.grantableLocked(pd))) || unusable {
			supply++
		}
	}
	return supply > waiting
}

func (p *Pool) oldestIdleLocked(s Sort) *pod {
	var idle []*pod
	for _, pd := range p.pods {
		if pd.sort() == s && p.grantableLocked(pd) {
			idle = append(idle, pd)
		}
	}
	sort.Slice(idle, func(i, j int) bool {
		if !idle[i].IdleSince.Equal(idle[j].IdleSince) {
			return idle[i].IdleSince.Before(idle[j].IdleSince)
		}
		return idle[i].Name < idle[j].Name
	})
	if len(idle) == 0 {
		return nil
	}
	return idle[0]
}

func (p *Pool) grantLocked(w *waiter, pd *pod) {
	id, err := randomID(p.rand, 16)
	if err != nil {
		w.done <- outcome{reply: refuse("cannot make a lease id")}
		return
	}
	now := p.now()
	p.chargeIdleLocked(pd, now)
	hash := hashID(id)
	origin := normalOrigin(w.req.Origin)
	l := &lease{Plan: w.req.Plan, Branch: w.req.Branch, Run: w.req.Run, Pod: pd.Name, Granted: now,
		Expires: now.Add(p.cfg.lease()), Price: pd.Machine.PricePerHour, Origin: &origin, Repository: w.own}
	p.leases[hash] = l
	pd.Lease, pd.IdleSince = hash, time.Time{}
	p.saveLease(hash, l)
	p.savePod(pd)
	p.log.Info("granted", "plan", l.Plan, "branch", l.Branch, "pod", pd.Name)
	w.done <- outcome{id: id, hash: hash}
}

// startRentalLocked records a starting pod and rents it in the background, for the landing request w when it is one; it
// returns the pod's name, empty when no name could be made.
func (p *Pool) startRentalLocked(s Sort, w *waiter) string {
	suffix, err := randomID(p.rand, 4)
	if err != nil {
		p.log.Error("cannot name a pod", "err", err)
		return ""
	}
	name := p.cfg.prefixOf(s) + suffix
	pd := &pod{Name: name, Started: p.now(), CPU: s.CPU, RAMGB: s.RAMGB, Image: s.Image, Registry: s.Registry, Repository: s.Repository}
	if s.Dev {
		pd.Kind = KindDev
	}
	if w != nil {
		pd.Kind, pd.For, pd.Repository, w.pod = KindLanding, normalOrigin(w.req.Origin).For, w.repository, name
	}
	p.pods[name] = pd
	p.wg.Add(1)
	go p.rent(name, s)
	return name
}

func (p *Pool) rent(name string, s Sort) {
	defer p.wg.Done()
	var (
		machine Machine
		by      Provider
		last    Provider // the last provider tried
		failed  Provider // the last whose rental made a pod that failed: no stock made none
		why     error    // why there is no pod: ErrNoSize only when every provider asked said so
	)
	tries := &tryCollector{now: p.now}
	ctx := context.WithValue(p.ctx, tryKey{}, tries)
	p.mu.Lock()
	var up []Provider // a rental needs the list to find and remove the pod, so a provider that is down is skipped
	for _, prov := range p.providers {
		if !p.downLocked(prov.Name()) && prov.Rents(s) && !s.LeavesOut(prov.Name()) {
			up = append(up, prov)
		}
	}
	if (s.Dev || s.Landing) && len(up) > 0 { // the pod may exist at the provider from the first call: a record that outlives a restart
		pd := p.pods[name]
		pd.Provider, pd.Pending = up[0].Name(), true
		p.savePod(pd)
	}
	asked := p.askedLocked(s, p.pods[name].Repository)
	p.mu.Unlock()
	for _, prov := range up {
		m, err := prov.Rent(ctx, name, asked)
		if err == nil {
			machine, by = m, prov
			break
		}
		tries.note(prov.Name(), err)
		last = prov
		if why == nil || errors.Is(why, ErrNoSize) {
			why = err
		}
		if !errors.Is(err, ErrNoStock) {
			failed = prov
		}
		p.log.Warn("a provider could not rent a pod", "provider", prov.Name(), "err", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	pd := p.pods[name]
	pd.Tries = tries.tries
	switch {
	case by != nil:
		pd.Provider, pd.Machine, pd.ready, pd.Pending, pd.IdleSince = by.Name(), machine, true, false, p.now()
		pd.Ready, pd.Listed = p.now(), p.now()
		p.savePod(pd)
	case s.Dev && last != nil && !errors.Is(why, ErrNoSize): // no size: no pod can exist, so no place is held
		// A failed call may still have made the pod (past the HTTP limit, no id in the answer, the service stopping): keep
		// the record marked for removal, so the next list that answers removes the pod or finds it gone, and the pool
		// never records it as a dev pod it found.
		pd.Provider, pd.Removing, pd.Pending, pd.ready, pd.IdleSince = last.Name(), true, false, true, p.now()
		p.savePod(pd)
		pd.Reason = WhyRentalFailed // the record is written now; removing the entry later writes none
		p.savePod(pd)
		p.saveRecord(recordOf(pd, WhyRentalFailed, p.now()))
		p.health[last.Name()].next = p.now() // listed at the next tick
		p.failRentalLocked(s, pd, failed, why)
	default:
		delete(p.pods, name)
		if pd.Pending { // a landing or dev pod saved before its rental
			p.dropKey(podPrefix + name)
		}
		if !(s.Landing && last != nil && failed == nil) { // a landing that found no stock rented nothing: no record
			p.saveRecord(recordOf(pd, WhyRentalFailed, p.now()))
		}
		p.failRentalLocked(s, pd, failed, why)
	}
	p.dispatchLocked()
}

// failRentalLocked answers the request the rental was for: the landing request that named the pod, else the oldest of
// the sort. The reply names the provider whose pod failed, so a landing's holder can count it; with no stock (no card or
// CPU flavour was on offer, nothing was rented) it names none. A landing whose request is gone (its round ended) leaves the answer for the
// same pull request's next request. why is the providers' reason (see rent), nil when none was asked.
func (p *Pool) failRentalLocked(s Sort, pd *pod, failed Provider, why error) {
	o := noPod("no provider could rent a pod%s", p.downNoteLocked())
	switch {
	case failed != nil || why == nil:
	case errors.Is(why, ErrNoSize):
		o = noPod("no allowed CPU flavour gives the %d GB of repository %s%s", s.RAMGB, pd.Repository, p.downNoteLocked())
	default:
		o = noPod("no allowed %s is on offer%s", s.Wanted(), p.downNoteLocked())
	}
	if failed != nil {
		o.reply.Provider = failed.Name()
	}
	for i, w := range p.waiters {
		if (s.Landing && w.pod == pd.Name) || (!s.Landing && w.sort == s) {
			p.waiters = append(p.waiters[:i], p.waiters[i+1:]...)
			w.done <- o
			return
		}
	}
	if s.Landing && failed != nil {
		p.lostFails[landingFor{pd.Repository, pd.For}] = lostFail{o, p.now()}
	}
}

// askedLocked is the sort as a rental gets it: with the flavours of the repository's own CPU size.
func (p *Pool) askedLocked(s Sort, repository string) Sort {
	if s.RAMGB > 0 {
		s.Flavours = &p.cfg.repository(repository).CPUFlavours
	}
	return s
}

// leftOutLocked names the providers a landing request leaves out when none of the others rents a landing pod, else "".
func (p *Pool) leftOutLocked(s Sort) string {
	for _, prov := range p.providers {
		if prov.Rents(s) && !s.LeavesOut(prov.Name()) {
			return ""
		}
	}
	return strings.Join(s.Terms.ExcludeProviders, ", ")
}

// removeAsyncLocked removes a pod in the background.
func (p *Pool) removeAsyncLocked(name, why string) {
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		p.removePod(p.ctx, name, why)
	}()
}
