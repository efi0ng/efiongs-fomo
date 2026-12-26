package lease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Claim: COMMAND gets the pod's address, port, user and key path and never the key, the lease is renewed while it runs,
// and the pod is released with removal when it ends; the report holds the pod, its cost and no lease id.
func TestCommandGetsThePodAndKeyPathNeverTheKeyAndTheLeaseIsRenewedUntilItEnds(t *testing.T) {
	g := newRig(t, grant("pod-a", "prov"))
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "id")
	if err := os.WriteFile(keyFile, []byte("PRIVATE-KEY-BYTES"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(dir, "env.txt")
	g.settings.KeyFile, g.settings.Command = keyFile, []string{os.Args[0], "env", envFile}
	rep := g.run(context.Background())

	got, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"POD_ADDRESS=10.0.0.7", "POD_PORT=2222", "POD_USER=runner", "POD_KEY_FILE=" + keyFile, "POD_NAME=pod-a"} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("COMMAND's environment lacks %q:\n%s", want, got)
		}
	}
	if bytes.Contains(got, []byte("POD_KEY_FILE=PRIVATE")) || strings.Contains(string(got), "POD_PRIVATE") {
		t.Errorf("the key reached COMMAND's environment:\n%s", got)
	}
	_, releases, renews := g.pool.snapshot()
	if renews < 2 {
		t.Errorf("the lease was renewed %d times while COMMAND ran 150 ms at a 10 ms period", renews)
	}
	if len(releases) != 1 || !releases[0].Remove {
		t.Errorf("releases: %+v, want one with removal", releases)
	}
	if rep.End != EndDone || rep.ExitCode() != 0 || len(rep.Pods) != 1 || rep.Pods[0].Ended != EndDone || rep.TotalUSD != 0.25 || !rep.Pods[0].CostKnown {
		t.Errorf("report: %+v", rep)
	}
	data, _ := json.Marshal(rep)
	assertNoLease(t, "the report", data)
	assertNoLease(t, "the progress", g.progress.Bytes())
}

// Claim: an unfit host, a late pod, a pod the project's check refuses and a rental the pool gave up are each a failed
// start, the pods are released with removal, and the progress lines tell each event as it comes.
func TestAnUnfitOrLateOrRefusedPodAndAGivenUpRentalAreFailedStarts(t *testing.T) {
	g := newRig(t, grant("pod-busy", "a"), grant("pod-late", "b"), grant("pod-refused", "c"), gaveUp("d"), grant("pod-good", "e"))
	g.settings.Ready, g.settings.Check = time.Minute, []string{os.Args[0], "refuse-pod", "pod-refused"}
	g.reader = func(_ context.Context, a pool.PodAccess) (Reading, error) {
		switch a.Name {
		case "pod-busy":
			return Reading{Free: 4, Slowdown: 1}, nil
		case "pod-late":
			g.clock.After(2 * time.Minute) // the pod answers no more in the time it has
			return Reading{}, errUnreachable
		}
		return fitHost, nil
	}
	rep := g.run(context.Background())

	if rep.End != EndDone || len(rep.FailedStarts) != 4 {
		t.Fatalf("report: %+v", rep)
	}
	for i, want := range []struct{ provider, why string }{{"a", "free CPUs"}, {"b", "not fit"}, {"c", "check refused"}, {"d", "gave up"}} {
		if f := rep.FailedStarts[i]; f.Provider != want.provider || !strings.Contains(f.Why, want.why) {
			t.Errorf("failed start %d: %+v, want provider %s with %q", i, f, want.provider, want.why)
		}
	}
	_, releases, _ := g.pool.snapshot()
	if len(releases) != 4 { // three dropped pods and the good one; the given-up rental had no lease
		t.Fatalf("%d releases, want 4", len(releases))
	}
	for _, r := range releases {
		if !r.Remove {
			t.Errorf("a release without removal: %+v", r)
		}
	}
	var names []string
	for _, e := range g.events() {
		names = append(names, e.Event)
	}
	want := "waiting running dropped failed_start waiting running dropped failed_start waiting running dropped failed_start waiting failed_start waiting running"
	if strings.Join(names, " ") != want {
		t.Errorf("progress events:\n got %s\nwant %s", strings.Join(names, " "), want)
	}
}

// Claim: a rental that found no card on offer is no failed start: the run says it is waiting (with why), asks again, and
// the pod it is then granted is its first.
func TestNoCardOnOfferIsWaitedForAndIsNoFailedStart(t *testing.T) {
	g := newRig(t, noStock(), noStock(), grant("pod-a", "a"))
	rep := g.run(context.Background())
	if rep.End != EndDone || len(rep.FailedStarts) != 0 {
		t.Fatalf("report: %+v", rep)
	}
	waits := 0
	for _, e := range g.events() {
		if e.Event == "waiting" && strings.Contains(e.Why, "no allowed card") {
			waits++
		}
	}
	if waits != 2 {
		t.Errorf("%d waiting lines naming why, want 2: %s", waits, g.progress.String())
	}
}

// Claim: the Nth failed start stops the run, and renting stops after the renting limit; each is "no pod" with exit 5.
func TestTooManyFailedStartsAndTheRentingLimitEndTheRun(t *testing.T) {
	g := newRig(t, grant("p1", "a"), grant("p2", "a"), grant("p3", "b"))
	g.settings.MaxFailedStarts = 3
	g.reader = func(context.Context, pool.PodAccess) (Reading, error) { return Reading{Free: 1, Slowdown: 1}, nil }
	rep := g.run(context.Background())
	if rep.End != EndNoPod || len(rep.FailedStarts) != 3 || rep.ExitCode() != ExitNoPod || !strings.Contains(rep.Reason, "3 starts failed") {
		t.Errorf("failed starts: %+v", rep)
	}
	if reqs, _, _ := g.pool.snapshot(); len(reqs) != 3 {
		t.Errorf("%d requests: no pod was asked for after the limit", len(reqs))
	}

	g = newRig(t) // the pool always says "no pod" early: the rounds go on until the limit
	before := g.clock.Now()
	rep = g.run(context.Background())
	reqs, _, _ := g.pool.snapshot()
	if rep.End != EndNoPod || !strings.Contains(rep.Reason, "no pod") {
		t.Errorf("renting limit: %+v", rep)
	}
	if spent := g.clock.Now().Sub(before); spent < 15*time.Minute || spent > 16*time.Minute || len(reqs) < 14 {
		t.Errorf("renting went on %s over %d requests, want 15 minutes in rounds", spent, len(reqs))
	}
}

// Claim: two pods removed before use put their provider on the request's leave-out list, and the request carries the
// landing's terms.
func TestTwoPodsRemovedBeforeUseLeaveTheirProviderOut(t *testing.T) {
	g := newRig(t, grant("p1", "a"), gaveUp("a"), grant("p3", "b"))
	g.settings.ExcludeProviders, g.settings.Cards, g.settings.MaxPricePerHour = []string{"z"}, []string{"card-x", "card-y"}, 1.25
	g.reader = func(_ context.Context, a pool.PodAccess) (Reading, error) {
		if a.Provider == "a" {
			return Reading{Free: 1}, nil
		}
		return fitHost, nil
	}
	rep := g.run(context.Background())
	reqs, _, _ := g.pool.snapshot()
	if rep.End != EndDone || len(reqs) != 3 {
		t.Fatalf("report %+v after %d requests", rep, len(reqs))
	}
	for i, want := range [][]string{{"z"}, {"z"}, {"z", "a"}} {
		if got := reqs[i].ExcludeProviders; strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("request %d leaves out %v, want %v", i, got, want)
		}
	}
	first := reqs[0]
	if first.Kind != pool.KindLanding || first.Origin == nil || first.Origin.For != "PR-1" || first.MaxPricePerHour != 1.25 || strings.Join(first.Cards, ",") != "card-x,card-y" {
		t.Errorf("request: %+v", first)
	}
}

// Claim: the cap counts from the used pod's own start (a failed start before it is outside it), ends the pod with
// removal and is reported as "cap" with exit 3.
func TestTheCapEndsTheUsedPodAtItsTimeNotCountingFailedStarts(t *testing.T) {
	g := newRig(t, grant("pod-unfit", "a"), grant("pod-used", "b"))
	g.settings.Cap, g.settings.Command = 300*time.Millisecond, []string{os.Args[0], "sleep"}
	g.reader = func(_ context.Context, a pool.PodAccess) (Reading, error) {
		if a.Name == "pod-unfit" {
			time.Sleep(250 * time.Millisecond) // a failed start that takes most of a cap
			return Reading{Free: 1}, nil
		}
		return fitHost, nil
	}
	began := time.Now()
	rep := g.run(context.Background())
	_, releases, _ := g.pool.snapshot()
	if rep.End != EndCap || rep.ExitCode() != ExitCap || len(rep.Pods) != 2 || rep.Pods[1].Ended != EndCap || len(releases) != 2 || !releases[1].Remove {
		t.Fatalf("report %+v, releases %+v", rep, releases)
	}
	if held := g.pool.releasedAt[1].Sub(began); held < 550*time.Millisecond {
		t.Errorf("the cap came %s after the run began, 250 ms of which a failed start: it counted that", held)
	}
	if time.Since(began) > 10*time.Second {
		t.Error("COMMAND was not stopped at the cap")
	}
}

// Claim: an older pool's refusal of kind "landing" ends the run as "no pod", naming the refusal, with no pod held.
func TestAnOlderPoolsRefusalOfLandingEndsTheRunAsNoPod(t *testing.T) {
	g := newRig(t, pool.Reply{V: 1, Error: `kind is "dev" or left out`})
	rep := g.run(context.Background())
	if rep.End != EndNoPod || !strings.Contains(rep.Reason, `kind is "dev" or left out`) || len(rep.Pods) != 0 || rep.ExitCode() != ExitNoPod {
		t.Errorf("report: %+v", rep)
	}
}

// Claim: a run that asks for a CPU pod goes on with a card pod, and says why once, where the pool gives none: a pool of
// an older release refuses the request, and one that rents no CPU pods grants a card.
func TestACPUPodThePoolDoesNotGiveIsACardPodAndSaidOnce(t *testing.T) {
	cpuGrant := grant("pod-a", "prov")
	cpuGrant.CPU = true
	old := "a landing request needs origin.for, a price that is not negative, and no cpu"
	for name, c := range map[string]struct {
		script []pool.Reply
		asked  []bool
		said   []string
	}{
		"a CPU pod":     {[]pool.Reply{cpuGrant}, []bool{true}, nil},
		"an older pool": {[]pool.Reply{{V: 1, Error: old}, grant("pod-a", "prov")}, []bool{true, false}, []string{"the pool refused one (" + old + ")"}},
		"no CPU pods":   {[]pool.Reply{grant("pod-a", "prov")}, []bool{true}, []string{"the pool rents none for this request"}},
	} {
		g := newRig(t, c.script...)
		g.settings.CPU = true
		rep := g.run(context.Background())
		requests, _, _ := g.pool.snapshot()
		var asked []bool
		for _, in := range requests {
			asked = append(asked, in.CPU)
		}
		var said []string
		for _, e := range g.events() {
			if e.Event == "card_pod" {
				said = append(said, e.Why)
			}
		}
		if rep.End != EndDone || !slices.Equal(asked, c.asked) || !slices.Equal(said, c.said) {
			t.Errorf("%s: end %q, asked %v, said %q", name, rep.End, asked, said)
		}
	}
}

// Claim: a lease the pool no longer renews ends the work: the pod is released and the run is "stopped" with the cause.
func TestALeaseThatCannotBeRenewedStopsTheRun(t *testing.T) {
	g := newRig(t, grant("pod-a", "prov"))
	g.pool.renewReply = &pool.Reply{V: 1, Error: "the lease has ended"}
	g.settings.Command = []string{os.Args[0], "ignore"}
	g.settings.Grace = 100 * time.Millisecond
	rep := g.run(context.Background())
	_, releases, _ := g.pool.snapshot()
	if rep.End != EndStopped || !strings.Contains(rep.Reason, "the lease has ended") || len(releases) != 1 || !releases[0].Remove {
		t.Errorf("report %+v, releases %+v", rep, releases)
	}
}

// Claim: the SSH reader runs the reading command on the pod it was given, with the key, and reads the JSON line.
func TestTheSSHReaderRunsTheReadingOnThePodAndRefusesAChangedHostKey(t *testing.T) {
	reader, pod := sshReader(t, `{"host_cpus":16,"load":2,"free":14,"workers":16,"single_s":1,"parallel_s":1.2,"slowdown":1.2}`)
	rd, err := reader(context.Background(), pod)
	if want := (Reading{HostCPUs: 16, Load: 2, Free: 14, Workers: 16, Slowdown: 1.2}); err != nil || rd != want {
		t.Fatalf("reading %+v, err %v", rd, err)
	}
	pod.HostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOtherKeyOtherKeyOtherKeyOtherKeyOtherKeyOtherK"
	if _, err := reader(context.Background(), pod); err == nil {
		t.Error("a pod showing another host key was read")
	}
}

// Claim: a host refused as busy is reported with its whole reading: its CPUs, load, free CPUs, workers and slowdown.
func TestABusyHostIsRefusedWithItsWholeReading(t *testing.T) {
	s := Settings{MinFreeCPUs: 8, MaxSlowdown: 2}
	slow := Reading{HostCPUs: 16, Load: 3.5, Free: 12.5, Workers: 16, Slowdown: 2.07}
	if got, want := busy(slow, s), "the host slows CPU work 2.07 times, over 2.00 (16 host CPUs, load 3.50, 12.5 free CPUs, 16 workers, slowdown 2.07)"; got != want {
		t.Errorf("slow host:\n got %s\nwant %s", got, want)
	}
	full := Reading{HostCPUs: 16, Load: 10, Free: 6, Workers: 12, Slowdown: 1.1}
	if got, want := busy(full, s), "the host has 6.0 free CPUs, under 8.0 (16 host CPUs, load 10.00, 6.0 free CPUs, 12 workers, slowdown 1.10)"; got != want {
		t.Errorf("full host:\n got %s\nwant %s", got, want)
	}
	if got := busy(Reading{HostCPUs: 16, Free: 16, Workers: 12, Slowdown: 1.5}, s); got != "" {
		t.Errorf("a fit host was refused: %s", got)
	}
}

// Claim: a pod dropped at its ready limit is reported with the last read that failed on its own (here a reading command
// the pod does not have), not with the read the limit cut off; a pod whose every read was cut off is reported with that.
func TestALatePodIsReportedWithItsLastRealFailure(t *testing.T) {
	g := newRig(t, grant("pod-missing", "a"), grant("pod-silent", "b"), grant("pod-good", "c"))
	g.settings.Ready = 300 * time.Millisecond
	var mu sync.Mutex
	reads := map[string]int{}
	g.reader = func(ctx context.Context, a pool.PodAccess) (Reading, error) {
		mu.Lock()
		reads[a.Name]++
		n := reads[a.Name]
		mu.Unlock()
		switch {
		case a.Name == "pod-missing" && n == 1:
			return Reading{}, errors.New("exit status 127: sh: 1: pod-check: not found")
		case a.Name != "pod-good": // the read hangs until the limit cuts it off
			<-ctx.Done()
			return Reading{}, errors.New("dial tcp 10.0.0.7:2222: i/o timeout")
		}
		return fitHost, nil
	}
	rep := g.run(context.Background())

	if rep.End != EndDone || len(rep.FailedStarts) != 2 {
		t.Fatalf("report: %+v", rep)
	}
	if why := rep.FailedStarts[0].Why; !strings.Contains(why, "exit status 127") || strings.Contains(why, "i/o timeout") {
		t.Errorf("the pod without the reading command was dropped as %q, want its exit status 127", why)
	}
	if why := rep.FailedStarts[1].Why; !strings.Contains(why, "i/o timeout") {
		t.Errorf("the pod that never answered was dropped as %q, want the cut-off read", why)
	}
}
