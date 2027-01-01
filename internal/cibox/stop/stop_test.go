package stop_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

// The jobs end, then the pool's service, then the sweep, then the Droplet goes; the words and the line the Services Monitor parses are today's.
func TestStopEndsTheBoxInOrderAndSaysWhatItDid(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.jobsRunning, w.jobsEndAfter = []string{"job-1"}, 1
	if err := w.stop(w.live(), stop.Options{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"landing-asked 100.64.0.7", "stop-file", "landing-asked 100.64.0.7", "jobs-stop", "pool-stop", "cistore-stop", "sweep /creds", "logout", "delete-droplet 4001", "delete-firewall fw-example-factory"}
	if !w.eventsIn(want...) {
		t.Errorf("events %q, want in order %q", w.events, want)
	}
	for _, line := range []string{"jobs interrupted: job-1; waiting up to 150 s for them to end\n", "the jobs ended\n", "pool pods removed: 1\n",
		"destroyed Droplet 4001: up 1 h 30 min, cost $0.0134\n", "left in DigitalOcean: 0 Droplets, 0 firewalls\n"} {
		if !strings.Contains(w.said(), line) {
			t.Errorf("output lacks %q:\n%s", line, w.said())
		}
	}
}

// A newer box of the same name is not the stop's to destroy, and the firewall it needs stays.
func TestStopDestroysOnlyTheDropletItSawAndKeepsTheFirewallANewerOneNeeds(t *testing.T) {
	w := newWorld(t)
	w.landings = []string{"running", "running", "idle"}
	w.onSleep = func() { w.droplets = append(w.droplets, w.droplet(liveName, 4002)) }
	if err := w.stop(w.live(), stop.Options{Wait: true}); err != nil {
		t.Fatal(err)
	}
	if !w.has("delete-droplet 4001") || w.has("delete-droplet 4002") || w.has("delete-firewall fw-example-factory") {
		t.Errorf("events %q", w.events)
	}
	if !strings.Contains(w.said(), "left in DigitalOcean: 1 Droplets, 1 firewalls\n") {
		t.Errorf("output:\n%s", w.said())
	}
}

// A landing that is running, that started late or that cannot be read prevents the deletion without --force, and the daemon's request is taken back.
func TestStopWithoutForceKeepsTheDropletWhenALandingRunsStartedLateOrCannotBeRead(t *testing.T) {
	for _, c := range []struct {
		name     string
		landings []string
		words    string
	}{
		{"running", []string{"running"}, "A landing is running on the box. Use --wait"},
		{"started after the request", []string{"idle", "running"}, "A landing is running on the box. Use --wait"},
		{"cannot be read", []string{"unknown"}, "could not be asked whether a landing is running. Use --force"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.landings = c.landings
			err := w.stop(w.live(), stop.Options{})
			if !errors.Is(err, stop.ErrRefused) || !strings.Contains(w.said(), c.words) {
				t.Fatalf("err %v, output %q", err, w.said())
			}
			if w.has("delete-droplet 4001") || len(w.droplets) != 1 {
				t.Errorf("a refused stop destroyed the box: %q", w.events)
			}
			// Only a request this run made is taken back: the others were another stop's.
			if made := w.has("stop-file"); made != w.has("stop-file-removed") {
				t.Errorf("request made %v, taken back %v: %q", made, w.has("stop-file-removed"), w.events)
			}
		})
	}
	w := newWorld(t) // --force destroys whatever it is doing and asks the daemon nothing
	w.landings = []string{"running"}
	if err := w.stop(w.live(), stop.Options{Force: true}); err != nil || w.has("stop-file") || !w.has("delete-droplet 4001") {
		t.Errorf("force: %v %q", err, w.events)
	}
}

// --wait waits for the landing, and gives up with nothing destroyed when it does not end; a box that went meanwhile is said.
func TestStopWaitWaitsForTheLandingAndSaysWhenItGivesUpOrTheBoxIsGone(t *testing.T) {
	w := newWorld(t)
	w.landings = []string{"running", "running", "running", "idle"}
	if err := w.stop(w.live(), stop.Options{Wait: true}); err != nil || !w.has("delete-droplet 4001") || !strings.Contains(w.said(), "a landing is running; waiting for it to finish\n") {
		t.Errorf("wait: %v %q %q", err, w.events, w.said())
	}
	w = newWorld(t)
	w.landings = []string{"running"}
	err := w.stop(w.live(), stop.Options{Wait: true})
	if !errors.Is(err, stop.ErrRefused) || w.has("delete-droplet 4001") || !w.has("stop-file-removed") || !strings.Contains(w.said(), "did not happen within 60 minutes; nothing was destroyed\n") {
		t.Errorf("timeout: %v %q %q", err, w.events, w.said())
	}
	w = newWorld(t)
	w.landings = []string{"running"}
	w.onSleep = func() { w.droplets = nil }
	if err := w.stop(w.live(), stop.Options{Wait: true}); err != nil || !strings.Contains(w.said(), "Droplet 4001 is already gone; nothing to stop\n") {
		t.Errorf("gone: %v %q", err, w.said())
	}
}

// A name that is neither the central Droplet's nor a trial's is refused before anything is asked; no box says so and still prints the line the Monitor reads.
func TestStopRefusesAnotherNameAndSaysWhenThereIsNothingToStop(t *testing.T) {
	w := newWorld(t)
	if err := w.stop(w.live(), stop.Options{Name: "someone-elses-box", Force: true}); !errors.Is(err, stop.ErrRefused) || !strings.Contains(w.said(), "is not a trial name") || len(w.events) != 0 {
		t.Errorf("name: %v %q %q", err, w.said(), w.events)
	}
	w = newWorld(t)
	w.droplets, w.fws = nil, nil
	if err := w.stop(w.live(), stop.Options{}); err != nil || w.said() != "example-factory: nothing to stop\nleft in DigitalOcean: 0 Droplets, 0 firewalls\n" {
		t.Errorf("none: %v %q", err, w.said())
	}
}

// The sweep takes only this box's pods: an empty prefix, another box's prefix, or the logins of another box's address sweep nothing, and the box still goes.
func TestTheSweepRefusesAnEmptyPrefixAndAnotherBoxsPrefixesAndLogins(t *testing.T) {
	for _, c := range []struct {
		name  string
		trial bool
		login login
		words string
	}{
		{"empty pod prefix", false, login{host: liveIP, pod: "", landing: "factory-ci-"}, "are not example-factory's"},
		{"a landing prefix of another box", false, login{host: liveIP, pod: "factory-review-", landing: "factory-other-ci-"}, "are not example-factory's"},
		{"a trial's logins in the live folder", false, login{host: liveIP, pod: "factory-trialpods-t1-", landing: "factory-trialci-t1-"}, "are not example-factory's"},
		{"another box's address", false, login{host: "100.64.0.99", pod: "factory-review-", landing: "factory-ci-"}, "are for the box at 100.64.0.99"},
		{"the live logins in a trial's folder", true, login{host: trialIP, pod: "factory-review-", landing: "factory-ci-"}, "are not factory-trial-t1's"},
		{"a trial's logins with no landing prefix", true, login{host: trialIP, pod: "factory-trialpods-t1-", landing: ""}, "are not factory-trial-t1's"},
		{"another trial's prefix", true, login{host: trialIP, pod: "factory-trialpods-t2-", landing: "factory-trialci-t1-"}, "are not factory-trial-t1's"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			folder, o := w.live(), stop.Options{Force: true}
			if c.trial {
				w.droplets = append(w.droplets, w.droplet(trialName, 5001))
				folder, o.Name = w.trial(), trialName
			}
			l := c.login
			w.logins[folder] = &l
			if err := w.stop(folder, o); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(w.said(), "pool sweep skipped: ") || !strings.Contains(w.said(), c.words) {
				t.Errorf("output:\n%s", w.said())
			}
			for _, e := range w.events {
				if strings.HasPrefix(e, "sweep") {
					t.Errorf("swept: %q", w.events)
				}
			}
			if !w.has("delete-droplet 4001") && !c.trial || !w.has("delete-droplet 5001") && c.trial {
				t.Errorf("the box was not destroyed: %q", w.events)
			}
		})
	}
	w := newWorld(t) // a box whose own pod prefix would reach a trial's pods sweeps nothing
	w.ownLogins()
	w.logins[w.live()].pod = "factory-trial" // the saved logins agree with the project's, which is the fault
	d := w.deps(w.live())
	d.Template = func() (string, error) {
		text, err := d.Box.PoolTemplate()
		return strings.Replace(text, "factory-review-", "factory-trial", 1), err
	}
	if err := stop.Run(t.Context(), d, stop.Options{Force: true}); err != nil || w.has("sweep /creds") || !strings.Contains(w.said(), "reaches pods that are not the box's") {
		t.Errorf("overlap: %v %q %q", err, w.events, w.said())
	}
}

// Claim: saved logins that name the box by its tailnet name are swept with only when that name is the box being stopped.
func TestTheSweepGoesByNameOnlyWhenTheNameIsTheBoxBeingStopped(t *testing.T) {
	holder := func(online bool) tailnet.Peer {
		return tailnet.Peer{HostName: "older", DNSName: "example-factory.tail.test.", Online: online, TailscaleIPs: []string{"100.64.0.99"}}
	}
	for _, c := range []struct {
		name  string
		setUp func(w *world)
		swept bool
	}{
		{"the box holds its name", func(*world) {}, true},
		{"an old machine holds the name", func(w *world) {
			w.boxDNS, w.others = "example-factory-1.tail.test.", []tailnet.Peer{holder(false)}
		}, false},
		{"the box is off the tailnet and an online machine holds the name", func(w *world) {
			w.offTailnet, w.others = true, []tailnet.Peer{holder(true)}
		}, false},
		{"two machines of the box's name are online and it holds the name", func(w *world) {
			w.others = []tailnet.Peer{{HostName: "example-factory", DNSName: "example-factory-1.tail.test.", Online: true, TailscaleIPs: []string{"100.64.0.99"}}}
		}, true},
		{"the box is off the tailnet and its gone machine holds the name", func(w *world) {
			w.offTailnet, w.others = true, []tailnet.Peer{holder(false)}
		}, true},
	} {
		w := newWorld(t)
		w.ownLogins()
		w.logins[w.live()].host = "example-factory.tail.test"
		c.setUp(w)
		if err := w.stop(w.live(), stop.Options{Force: true}); err != nil {
			t.Fatal(c.name, err)
		}
		if swept := slices.ContainsFunc(w.events, func(e string) bool { return strings.HasPrefix(e, "sweep") }); swept != c.swept {
			t.Errorf("%s: swept %t\n%s", c.name, swept, w.said())
		}
	}
}

// A live box started before its settings had a landing table has saved logins with no landing prefix: they are the box's, and the sweep still
// goes, with the box's own landing prefix and reserve.
func TestTheSweepGoesWithAnOlderSavedFileThatHasNoLandingPrefix(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.logins[w.live()].landing = ""
	if err := w.stop(w.live(), stop.Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	if !w.has("sweep /creds landing factory-ci- reserve 1") || strings.Contains(w.said(), "pool sweep skipped") {
		t.Errorf("events %q output:\n%s", w.events, w.said())
	}
}

// With a live box and a trial side by side, a stop of one reaches nothing of the other: its Droplet, firewall, logins and pods.
func TestStopOfOneBoxReachesNothingOfTheOther(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.droplets = append(w.droplets, w.droplet(trialName, 5001))
	w.fws = append(w.fws, cloud.Firewall{ID: "fw-" + trialName, Name: trialName})
	w.trialFolder()
	if err := os.MkdirAll(w.live(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.live()+"/agent.json", []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.stop(w.trial(), stop.Options{Name: trialName}); err != nil {
		t.Fatal(err)
	}
	if !w.eventsIn("pool-stop", "sweep /creds/trials/"+trialName, "delete-droplet 5001", "delete-firewall fw-"+trialName) {
		t.Errorf("events %q", w.events)
	}
	for _, e := range w.events {
		if strings.Contains(e, "4001") || strings.Contains(e, "fw-example-factory") || e == "sweep /creds" || strings.HasPrefix(e, "stop-file") || strings.HasPrefix(e, "landing-asked") {
			t.Errorf("the trial's stop reached the live box: %q", e)
		}
	}
	if _, err := os.Stat(w.trial()); !os.IsNotExist(err) {
		t.Errorf("the trial's folder stayed: %v", err)
	}
	if data, err := os.ReadFile(w.live() + "/agent.json"); err != nil || string(data) != "live" {
		t.Errorf("the live logins changed: %q %v", data, err)
	}
	w.events = nil // then the live box's stop reaches nothing of the trial's
	if err := w.stop(w.live(), stop.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, e := range w.events {
		if strings.Contains(e, "trials") || strings.Contains(e, "5001") {
			t.Errorf("the live stop reached the trial: %q", e)
		}
	}
}

// A job service, pool, broker or box that does not answer is said and never keeps the Droplet alive.
func TestAServiceThatDoesNotAnswerNeverKeepsTheDropletAlive(t *testing.T) {
	w := newWorld(t) // the jobs do not end, the pool service does not stop, the sweep fails, the pool does not list
	w.ownLogins()
	w.jobsRunning, w.jobsEndAfter, w.poolStopCode, w.sweepErr = []string{"job-1"}, 1000, 5, errors.New("exit 1")
	w.logins[w.live()].listErr = errors.New("no answer")
	if err := w.stop(w.live(), stop.Options{}); err != nil || !w.has("delete-droplet 4001") {
		t.Fatalf("%v %q", err, w.events)
	}
	for _, line := range []string{"jobs still running after 150 s: job-1; the pool's sweep removes their pods\n", "the pool service did not stop (5: Failed to stop factory-pool.service); sweeping anyway\n",
		"pool sweep failed (exit 1); look with `pod-pool list --provider`\n", "dev pods: can't tell (the pool does not answer)"} {
		if !strings.Contains(w.said(), line) {
			t.Errorf("output lacks %q:\n%s", line, w.said())
		}
	}
	w = newWorld(t) // the box itself does not answer: only --force goes on, and the Droplet still goes
	w.ownLogins()
	w.sshDown = true
	if err := w.stop(w.live(), stop.Options{}); !errors.Is(err, stop.ErrRefused) || w.has("delete-droplet 4001") {
		t.Errorf("a box that cannot be asked was destroyed without force: %v %q", err, w.events)
	}
	if err := w.stop(w.live(), stop.Options{Force: true}); err != nil || !w.has("delete-droplet 4001") || !strings.Contains(w.said(), "the job service did not answer (no answer from the box); going on\n") {
		t.Errorf("force: %v %q\n%s", err, w.events, w.said())
	}
	w = newWorld(t) // a job service that answers with something unreadable
	w.jobsDeaf = true
	if err := w.stop(w.live(), stop.Options{}); err != nil || !strings.Contains(w.said(), "the job service did not answer (no readable reply); going on\n") || !w.has("delete-droplet 4001") {
		t.Errorf("deaf: %v %q", err, w.said())
	}
}

// A trial has no landing to ask about and no daemon to ask, and says the dev pods it leaves.
func TestATrialStopAsksNoLandingAndNamesTheDevPodsItLeaves(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.logins[w.trial()].devPods = []string{"factory-trialdev-t1-a"}
	w.droplets = []cloud.Droplet{w.droplet(trialName, 5001)}
	w.landings = []string{"running"}
	if err := w.stop(w.trial(), stop.Options{Name: trialName}); err != nil {
		t.Fatal(err)
	}
	if w.has("stop-file") || w.has("landing-asked 100.64.0.8") || !w.has("delete-droplet 5001") {
		t.Errorf("events %q", w.events)
	}
	if !strings.Contains(w.said(), "dev pods left running: factory-trialdev-t1-a;") {
		t.Errorf("output:\n%s", w.said())
	}
}

// Without the pin the sweep has no program, and rented pods would stay running: a plain stop leaves the box as it is, and
// a forced one destroys it and says the pods were not swept.
func TestAStopWithNoPinIsRefusedUnlessForced(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.unpinned = errors.New("no Factory pin in /box: run `fomo-agents install` there")
	err := w.stop(w.live(), stop.Options{})
	if !errors.Is(err, stop.ErrRefused) || !strings.Contains(w.said(), w.unpinned.Error()) {
		t.Fatalf("err %v, output %q", err, w.said())
	}
	if len(w.events) != 0 || len(w.droplets) != 1 {
		t.Errorf("a refused stop touched the box: %q", w.events)
	}
	if err := w.stop(w.live(), stop.Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	if !w.has("delete-droplet 4001") || w.has("sweep /creds") || !strings.Contains(w.said(), "pool pods not swept: "+w.unpinned.Error()) {
		t.Errorf("events %q, output %q", w.events, w.said())
	}
}

// The pin is checked again after a wait: a stop that waited for a landing and lost the pin meanwhile destroys nothing and takes back its request.
func TestAStopThatLosesThePinWhileItWaitsDestroysNothing(t *testing.T) {
	w := newWorld(t)
	w.ownLogins()
	w.landings = []string{"running", "running", "idle"}
	w.onSleep = func() { w.unpinned = errors.New("no Factory pin in /box") }
	err := w.stop(w.live(), stop.Options{Wait: true})
	if !errors.Is(err, stop.ErrRefused) || !strings.Contains(w.said(), "no Factory pin in /box (or use --force") {
		t.Errorf("err %v, output %q", err, w.said())
	}
	if w.has("delete-droplet 4001") || !w.has("stop-file") || !w.has("stop-file-removed") {
		t.Errorf("events %q", w.events)
	}
}
