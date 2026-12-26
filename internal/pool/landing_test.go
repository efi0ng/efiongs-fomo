package pool_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// landingConfig has room for 3 pods, 1 of them kept for landings, and 1 more kept free of dev pods.
func landingConfig() pool.Config {
	c := testConfig
	c.MaxPods = 3
	c.Landing = &pool.Landing{Reserve: 1, NamePrefix: "land-"}
	return c
}

func landingIn(forPR string) pool.RequestIn {
	return pool.RequestIn{V: pool.ProtocolVersion, Plan: "land", Branch: "pr", Run: "r", WaitS: 60, Kind: pool.KindLanding,
		Origin: &pool.Origin{By: pool.OriginDaemon, For: forPR}}
}

func (r *rig) landing(forPR string) pool.Reply {
	r.t.Helper()
	return r.pool.Request(r.ctx, landingIn(forPR))
}

// Claims 1 and 2: a landing takes the reserved place when the shared places are full, and neither reviews nor dev pods
// ever take it; the grant names the pod's kind, and the time it began to run.
func TestALandingTakesTheReservedPlaceThatReviewsAndDevPodsNeverTake(t *testing.T) {
	cfg := landingConfig()
	cfg.MaxPods = 5
	cfg.Dev = &pool.Dev{NamePrefix: "dev-", KeepFree: 1, CapHours: 12, Image: "img"} // dev limit: 5 - 1 - 1 = 3
	r := newRig(t, cfg)
	for _, plan := range []string{"d1", "d2", "d3"} {
		if d := r.devRequest(plan, false); !d.OK {
			t.Fatalf("dev %s: %+v", plan, d)
		}
	}
	if full := r.devRequest("d4", false); full.OK || !full.Full {
		t.Fatalf("a fourth dev pod: %+v", full)
	}
	review := r.request("a") // the 4th place: 5 less the reserve
	full := r.pool.Request(r.ctx, pool.RequestIn{V: pool.ProtocolVersion, Plan: "b", Branch: "b", WaitS: 60, RefuseIfFull: true})
	if !review.OK || full.OK || !full.Full {
		t.Fatalf("a review took the reserved place: %+v then %+v", review, full)
	}
	l := r.landing("PR-7")
	if !l.OK || l.Kind != pool.KindLanding || !strings.HasPrefix(l.Pod.Name, "land-") || l.RunningSince.IsZero() || r.fake.Rented()+r.other.Rented() != 5 {
		t.Fatalf("the landing: %+v", l)
	}
	if v, _ := r.podOf(l.Pod.Name); v.Kind != pool.KindLanding || v.Leased == nil {
		t.Errorf("the listing: %+v", v)
	}
}

// Claim 1: a landing waiting for a place is served before a review that waited longer: the place of a released review
// pod goes to the landing, not to the waiting review.
func TestAWaitingLandingIsServedBeforeAWaitingReview(t *testing.T) {
	r := newRig(t, landingConfig())
	a, b := r.request("a"), r.request("b") // the two shared places
	first := r.landing("PR-1")
	if !a.OK || !b.OK || !first.OK {
		t.Fatalf("setup: %+v %+v %+v", a, b, first)
	}
	reviewIn := pool.RequestIn{V: pool.ProtocolVersion, Plan: "late", Branch: "b", WaitS: 60}
	reviewTicket := r.pool.Enqueue(reviewIn) // queued first
	landingTicket := r.pool.Enqueue(landingIn("PR-2"))
	review := make(chan pool.Reply, 1)
	go func() { review <- reviewTicket.Wait(r.ctx) }()
	r.release(a.Lease) // its pod is idle: the landing is served first, in a place made by removing it
	got := landingTicket.Wait(r.ctx)
	if !got.OK || got.Kind != pool.KindLanding || got.Pod.Name == first.Pod.Name {
		t.Fatalf("the second landing: %+v", got)
	}
	select {
	case rv := <-review:
		t.Fatalf("the review was served ahead: %+v", rv)
	default:
	}
	if rec := r.saved()[a.Pod.Name]; rec.Why != pool.WhyMadeRoom {
		t.Errorf("the idle pod's record: %+v", rec)
	}
}

// Claims 3 and 4: a landing's pod is removed at release and when its lease lapses, never idled or granted to another,
// also after the pool restarts with the removal not yet done; its record is kind landing with the pull request.
func TestALandingPodIsRemovedAtReleaseAndAtLapseAndNeverGrantedAgain(t *testing.T) {
	r := newRig(t, landingConfig())
	one := r.landing("PR-1")
	r.release(one.Lease)
	if r.fake.Has(one.Pod.Name) || r.fake.Removed()[0] != one.Pod.Name {
		t.Fatalf("the released landing pod stays: removed %v", r.fake.Removed())
	}
	if rec := r.saved()[one.Pod.Name]; rec.Kind != pool.KindLanding || rec.For != "PR-1" || rec.Why != pool.WhyReleased || len(rec.Uses) != 1 || rec.Uses[0].Origin.For != "PR-1" {
		t.Errorf("the record: %+v", rec)
	}
	if rv := r.request("a"); rv.Pod.Name == one.Pod.Name || strings.HasPrefix(rv.Pod.Name, "land-") {
		t.Errorf("a review got %s", rv.Pod.Name)
	}

	two := r.landing("PR-2") // its lease lapses
	r.tick(26 * time.Minute)
	if r.fake.Has(two.Pod.Name) {
		t.Fatalf("the lapsed landing pod stays")
	}
	if rec := r.saved()[two.Pod.Name]; rec.Why != pool.WhyLapsed {
		t.Errorf("the lapsed pod's record: %+v", rec)
	}

	r.fake.RemoveErr = errors.New("provider busy") // a release whose removal fails, then a restart
	three := r.landing("PR-3")
	r.release(three.Lease)
	r.open(landingConfig())
	r.fake.RemoveErr = nil
	if next := r.landing("PR-4"); next.Pod.Name == three.Pod.Name {
		t.Fatalf("the pod was granted again after a restart")
	}
	r.tick(20 * time.Second)
	if r.fake.Has(three.Pod.Name) {
		t.Errorf("the pod whose removal failed was not removed after the restart")
	}
}

// Claim 4: a landing pod whose request gave up while it was being rented is removed when nobody has taken it in a minute.
func TestALandingPodNobodyWaitsForIsRemoved(t *testing.T) {
	r := newRig(t, landingConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 1)
	ctx, cancel := context.WithCancel(r.ctx)
	got := make(chan pool.Reply, 1)
	go func() { got <- r.pool.Request(ctx, landingIn("PR-9")) }()
	name := <-r.fake.Entered
	cancel() // the request gives up while its pod is being rented
	<-got
	close(r.fake.Hold)
	r.pool.Wait()
	r.tick(61 * time.Second) // a minute for the caller to come back
	r.pool.Wait()
	if r.fake.Has(name) {
		t.Fatalf("the pod %s nobody waits for stays", name)
	}
	if rec := r.saved()[name]; rec.Kind != pool.KindLanding || rec.For != "PR-9" {
		t.Errorf("the record: %+v", rec)
	}
}

// Claim 6: the request's price ceiling, card order and left-out providers reach the rental; a provider left out is never
// asked.
func TestALandingRequestsTermsReachTheRental(t *testing.T) {
	r := newRig(t, landingConfig())
	in := landingIn("PR-1")
	in.MaxPricePerHour, in.Cards, in.ExcludeProviders = 0.9, []string{"card-b", "card-a"}, []string{"fake"}
	got := r.pool.Request(r.ctx, in)
	if !got.OK || got.Pod.Provider != "other" || r.fake.Rented() != 0 {
		t.Fatalf("%+v; the provider left out rented %d", got, r.fake.Rented())
	}
	sorts := r.other.SortsRented()
	if len(sorts) != 1 || !sorts[0].Landing || sorts[0].Terms == nil || sorts[0].Terms.MaxPricePerHour != 0.9 ||
		!slices.Equal(sorts[0].Terms.Cards, []string{"card-b", "card-a"}) || !slices.Equal(sorts[0].Terms.ExcludeProviders, []string{"fake"}) {
		t.Fatalf("the rental was asked for %+v", sorts)
	}
	for name, bad := range map[string]func(*pool.RequestIn){
		"no pull request":  func(in *pool.RequestIn) { in.Origin = nil },
		"a negative price": func(in *pool.RequestIn) { in.MaxPricePerHour = -1 },
	} {
		in := landingIn("PR-2")
		bad(&in)
		if got := r.pool.Request(r.ctx, in); got.OK || got.NoPod {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Claims 5 and 7: with no [landing] table a landing request is served with a new pod named with the pool's prefix,
// removed at its end and reserving no place; a request that an older client sends (no landing field) is served as before.
func TestAPoolWithNoLandingTableStillServesALandingAndAnOlderClient(t *testing.T) {
	r := newRig(t, testConfig)
	l := r.landing("PR-1")
	if !l.OK || !strings.HasPrefix(l.Pod.Name, "pool-") || l.Kind != pool.KindLanding {
		t.Fatalf("%+v", l)
	}
	r.release(l.Lease)
	if r.fake.Has(l.Pod.Name) {
		t.Fatalf("the landing pod stays")
	}
	var old pool.RequestIn
	if err := json.Unmarshal([]byte(`{"v":1,"plan":"p","branch":"b","run":"r","wait_s":60}`), &old); err != nil {
		t.Fatal(err)
	}
	a := r.pool.Request(r.ctx, old)
	r.release(a.Lease)
	if b := r.pool.Request(r.ctx, old); !b.OK || b.Pod.Name != a.Pod.Name || b.Kind != "" || r.fake.Rented() != 2 {
		t.Fatalf("an older client's request: %+v after %+v", b, a)
	}
}

// Claim 5: the start-up check (Sweep) removes a pod with no record under the landing prefix as under the pool's own,
// and leaves any other name.
func TestTheStartUpCheckCoversTheLandingPrefix(t *testing.T) {
	r := newRig(t, landingConfig())
	for _, n := range []string{"land-old", "pool-old", "elsewhere-1"} {
		r.fake.Add(n)
	}
	r.pool.Sweep(r.ctx)
	if want := []string{"land-old", "pool-old"}; !slices.Equal(r.fake.Removed(), want) || !r.fake.Has("elsewhere-1") {
		t.Fatalf("removed %v", r.fake.Removed())
	}
}

// Claim: a landing prefix that begins, or is begun by, the pool's or the dev prefix is refused, as is a reserve that
// leaves no place.
func TestALandingPrefixThatCouldMatchOtherPodsIsRefused(t *testing.T) {
	for name, mod := range map[string]func(*pool.Config){
		"begins the pool's": func(c *pool.Config) { c.Landing.NamePrefix = "pool-x-" },
		"is the pool's":     func(c *pool.Config) { c.Landing.NamePrefix = "pool-" },
		"begins the dev's":  func(c *pool.Config) { c.Landing.NamePrefix = "dev-x-" },
		"no reserve":        func(c *pool.Config) { c.Landing.Reserve = 0 },
		"no room for dev":   func(c *pool.Config) { c.Landing.Reserve = 2 },
	} {
		c := devConfig()
		c.MaxPods = 4
		c.Dev.KeepFree = 2
		c.Landing = &pool.Landing{Reserve: 1, NamePrefix: "land-"}
		if err := c.Validate(); err != nil {
			t.Fatalf("the good config: %v", err)
		}
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "landing") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Claim: a landing request whose rental every provider failed is answered "no pod" naming the provider that failed last,
// so the holder can count it against that provider.
func TestAGivenUpLandingRentalIsAnsweredNamingItsProvider(t *testing.T) {
	r := newRig(t, landingConfig())
	r.fake.RentErr, r.other.RentErr = errors.New("sold out"), errors.New("sold out")
	got := r.pool.Request(r.ctx, landingIn("PR-3"))
	if !got.NoPod || got.Provider == "" || !strings.Contains(got.Error, "no provider could rent a pod") {
		t.Fatalf("answer %+v", got)
	}
}

// Claim: a landing rental still under way when its caller's round ends is granted to the same pull request's next
// round, one pod rented in all; and a landing that makes room by removing an idle review pod removes one, not one a round.
func TestALandingRentalUnderWayAtTheEndOfARoundIsGrantedToTheNextRound(t *testing.T) {
	r := newRig(t, landingConfig())
	a, b := r.request("a"), r.request("b") // the two shared places
	r.release(a.Lease)
	r.tick(time.Second) // a has been idle longest: pod names are random, so equal idle times would pick by chance
	r.release(b.Lease)
	first := r.landing("PR-1") // fills the reserved place
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 4)
	t1 := r.pool.Enqueue(landingIn("PR-2")) // makes room by removing the idle review pod that has been idle longest
	name := <-r.fake.Entered
	r.tick(61 * time.Second) // its round ends with the rental still under way
	if got := t1.Wait(r.ctx); !got.NoPod {
		t.Fatalf("the first round: %+v", got)
	}
	t2 := r.pool.Enqueue(landingIn("PR-2"))
	close(r.fake.Hold)
	got := t2.Wait(r.ctx)
	if !got.OK || got.Pod.Name != name || r.fake.Rented() != 4 {
		t.Fatalf("the next round: %+v, %d rented", got, r.fake.Rented())
	}
	if removed := r.fake.Removed(); len(removed) != 1 || removed[0] != a.Pod.Name {
		t.Errorf("removed %v: the landing took the place of more than one review pod, or of the wrong one", removed)
	}
	if first.Pod.Name == name || !r.fake.Has(first.Pod.Name) {
		t.Errorf("the first landing's pod: %s", first.Pod.Name)
	}
}

// Claim: no card on offer is not a failed rental: the answer names no provider, and a pod that failed is blamed on the
// provider whose rental failed, not the last one tried.
func TestNoStockNamesNoProviderAndAFailedPodNamesItsOwn(t *testing.T) {
	r := newRig(t, landingConfig())
	noStock := fmt.Errorf("%w: no allowed card is on offer", pool.ErrNoStock)
	r.fake.RentErr, r.other.RentErr = noStock, noStock
	got := r.pool.Request(r.ctx, landingIn("PR-1"))
	if !got.NoPod || got.Provider != "" {
		t.Fatalf("no stock: %+v", got)
	}
	r.fake.RentErr = errors.New("the pod did not start") // the first tried failed with a pod; the last had no stock
	got = r.pool.Request(r.ctx, landingIn("PR-1"))
	if !got.NoPod || got.Provider != "fake" {
		t.Fatalf("a failed pod: %+v", got)
	}
}

// Claim: a CPU pod that is out of stock is said as one, not as a card.
func TestNoStockOfACPUPodNamesAFlavour(t *testing.T) {
	r := newRig(t, cpuLandingConfig())
	noStock := fmt.Errorf("%w: nothing", pool.ErrNoStock)
	r.fake.RentErr, r.other.RentErr = noStock, noStock
	if got := r.pool.Request(r.ctx, cpuLandingIn("PR-1")); !got.NoPod || !strings.Contains(got.Error, "no allowed CPU flavour is on offer") {
		t.Errorf("no stock: %+v", got)
	}
}

// Claim: the places kept for landings are not taken off reviews and dev pods twice: with a landing pod holding the
// reserved place the other places are theirs.
func TestAHeldLandingPodIsThePlaceKeptForLandings(t *testing.T) {
	cfg := devConfig()
	cfg.MaxPods = 5
	cfg.Dev.KeepFree = 1
	cfg.Landing = &pool.Landing{Reserve: 1, NamePrefix: "land-"}
	r := newRig(t, cfg)
	if l := r.landing("PR-1"); !l.OK {
		t.Fatalf("the landing: %+v", l)
	}
	for _, plan := range []string{"d1", "d2", "d3"} {
		if d := r.devRequest(plan, false); !d.OK {
			t.Fatalf("dev %s: %+v", plan, d)
		}
	}
	if rv := r.askIfFull("a"); !rv.OK { // 5 places: the landing, 3 dev and this one
		t.Fatalf("a review with the landing holding the reserved place: %+v", rv)
	}
	if full := r.devRequest("d4", false); full.OK || !full.Full {
		t.Fatalf("a fourth dev pod: %+v", full)
	}
}

// Claim: a landing request that leaves out every provider is refused at once, naming them, not made to wait.
func TestALandingThatLeavesOutEveryProviderIsRefusedAtOnce(t *testing.T) {
	r := newRig(t, landingConfig())
	in := landingIn("PR-1")
	in.ExcludeProviders = []string{"fake", "other"}
	got := r.pool.Request(r.ctx, in)
	if got.OK || got.NoPod || !strings.Contains(got.Error, "fake") || !strings.Contains(got.Error, "other") {
		t.Fatalf("answer %+v", got)
	}
}

// Claim: a landing pod being rented is saved before the provider is called, so a restart that loses the rental still
// has its record, with the pull request, and removes the pod instead of recording a pod it found.
func TestALandingPodIsSavedBeforeItsRentalSoARestartKeepsItsRecord(t *testing.T) {
	r := newRig(t, landingConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 1)
	r.pool.Enqueue(landingIn("PR-5"))
	name := <-r.fake.Entered
	r.fake.Add(name) // the provider made the pod before the service stopped
	r.open(landingConfig())
	r.pool.Sweep(r.ctx)
	if r.fake.Has(name) {
		t.Fatalf("the pod of a rental under way at a restart stays")
	}
	if rec := r.saved()[name]; rec.Kind != pool.KindLanding || rec.For != "PR-5" {
		t.Errorf("the record: %+v", rec)
	}
}

// Claim: a landing rental that fails after its caller's round ended is not lost: the same pull request's next request
// is told, naming the provider, so the lease counts the failed start.
func TestALandingRentalThatFailsBetweenRoundsIsToldToTheNextRequest(t *testing.T) {
	r := newRig(t, landingConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 2)
	t1 := r.pool.Enqueue(landingIn("PR-3"))
	<-r.fake.Entered
	r.tick(61 * time.Second)
	t1.Wait(r.ctx)
	r.fake.RentErr, r.other.RentErr = errors.New("the pod did not start"), errors.New("the pod did not start")
	close(r.fake.Hold)
	r.pool.Wait()
	if got := r.pool.Request(r.ctx, landingIn("PR-3")); !got.NoPod || got.Provider == "" {
		t.Fatalf("the next request: %+v", got)
	}
}

// A rental that takes time after the provider reports the pod running (reachability, the watchdog) does not move the
// grant's running_since: the ready limit and the spend cap count from the running time.
func TestAGrantsRunningSinceIsWhenTheProviderReportedRunning(t *testing.T) {
	r := newRig(t, landingConfig())
	running := r.clock.Now()
	r.fake.RunningAt = running
	r.clock.Advance(2 * time.Minute) // the rental's remaining work: Rent returns this much later
	l := r.landing("PR-8")
	if !l.OK || !l.RunningSince.Equal(running) {
		t.Fatalf("running_since %v, want %v (the grant: %+v)", l.RunningSince, running, l)
	}
}

func cpuLandingConfig() pool.Config {
	c := landingConfig()
	c.CPU = &pool.CPU{MaxPricePerHour: 0.2, DiskGB: 40, Flavours: []string{"cpu5c"}, VCPUs: 4, RAMGB: 8}
	return c
}

func cpuLandingIn(forPR string) pool.RequestIn {
	in := landingIn(forPR)
	in.CPU = true
	return in
}

// Claim: a CPU landing pod is a landing pod: a new one, in the reserved place and under max_pods, removed at release, at
// lapse and when its request gave up and nobody takes it; a card request of the same pull request never takes it over.
func TestACPULandingPodIsALandingPodAndACardRequestNeverTakesIt(t *testing.T) {
	r := newRig(t, cpuLandingConfig())
	a, b := r.request("a"), r.request("b") // the two shared places
	one := r.pool.Request(r.ctx, cpuLandingIn("PR-1"))
	if !a.OK || !b.OK || !one.OK || !one.CPU || one.Kind != pool.KindLanding || !strings.HasPrefix(one.Pod.Name, "land-") {
		t.Fatalf("the CPU landing: %+v", one)
	}
	full := cpuLandingIn("PR-2")
	full.RefuseIfFull = true
	if got := r.pool.Request(r.ctx, full); got.OK || !got.Full {
		t.Fatalf("a fourth pod under max_pods 3: %+v", got)
	}
	r.release(one.Lease)
	if r.fake.Has(one.Pod.Name) {
		t.Fatalf("the released CPU landing pod stays")
	}
	two := r.pool.Request(r.ctx, cpuLandingIn("PR-2"))
	r.tick(26 * time.Minute)
	if r.fake.Has(two.Pod.Name) || r.saved()[two.Pod.Name].Why != pool.WhyLapsed || !r.saved()[two.Pod.Name].CPU {
		t.Fatalf("the lapsed CPU landing pod: %+v", r.saved()[two.Pod.Name])
	}

	r = newRig(t, cpuLandingConfig())
	r.fake.Hold, r.fake.Entered = make(chan struct{}), make(chan string, 2)
	ctx, cancel := context.WithCancel(r.ctx)
	got := make(chan pool.Reply, 1)
	go func() { got <- r.pool.Request(ctx, cpuLandingIn("PR-9")) }()
	orphan := <-r.fake.Entered
	cancel()
	<-got
	close(r.fake.Hold)
	r.pool.Wait()
	card := r.landing("PR-9")
	if !card.OK || card.CPU || card.Pod.Name == orphan {
		t.Fatalf("a card request of the same pull request: %+v (the CPU pod nobody waits for is %s)", card, orphan)
	}
	r.tick(61 * time.Second)
	r.pool.Wait()
	if r.fake.Has(orphan) || r.saved()[orphan].Why != pool.WhyUnclaimed {
		t.Errorf("the CPU pod nobody waits for stays: %+v", r.saved()[orphan])
	}
}

// Claim: where the pool can rent a landing no CPU pod (no [cpu] table, or no provider the request may use rents one),
// it rents a card pod and the grant says so.
func TestACPULandingThePoolCannotRentGetsACardPod(t *testing.T) {
	noTable := newRig(t, landingConfig())
	onlyOther := newRig(t, cpuLandingConfig())
	onlyOther.other.NoDev = true // as a provider that rents no CPU pods
	leftOut := cpuLandingIn("PR-1")
	leftOut.ExcludeProviders = []string{"fake"}
	for name, c := range map[string]struct {
		r  *rig
		in pool.RequestIn
	}{"no table": {noTable, cpuLandingIn("PR-1")}, "its CPU provider left out": {onlyOther, leftOut}} {
		got := c.r.pool.Request(c.r.ctx, c.in)
		sorts := append(c.r.fake.SortsRented(), c.r.other.SortsRented()...)
		if !got.OK || got.CPU || got.Kind != pool.KindLanding || len(sorts) != 1 || sorts[0].CPU || !sorts[0].Landing {
			t.Errorf("%s: %+v, rented %+v", name, got, sorts)
		}
	}
}
