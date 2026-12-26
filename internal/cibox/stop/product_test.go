package stop_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
)

// stopProduct stops the box of the box file's product, whose Droplet is seen first of two of its name.
func stopProduct(t *testing.T, o stop.Options, change func(w *world)) (*world, error) {
	t.Helper()
	w := newWorld(t)
	name := o.Name
	if name == "" {
		name = "example-product"
	}
	w.droplets = []cloud.Droplet{w.droplet("example-factory", 4001), w.droplet(name, 4009), w.droplet(name, 4010)}
	w.fws = []cloud.Firewall{{ID: "fw-" + name, Name: name}}
	change(w)
	central := boxtest.Central(t)
	d := w.deps("")
	d.Box = central.ProductBoxOf(central.Central.Products[0])
	return w, stop.Run(context.Background(), d, o)
}

// A product box is asked about its running jobs before it goes, a trial's too: it is refused, waited for or forced. It
// is destroyed by the id the stop saw, so neither the central Droplet nor a newer box of its name goes, and no pool is
// swept.
func TestAProductBoxStopAsksAboutItsJobsAndDestroysByID(t *testing.T) {
	busy := func(w *world) { w.jobsRunning = []string{"pr-test-abc-1"} }
	for name, c := range map[string]struct {
		o         stop.Options
		change    func(w *world)
		want      string
		destroyed bool
	}{
		"a job runs":         {change: busy, want: "A job is running on the box. Use --wait"},
		"a trial's job runs": {o: stop.Options{Name: "factory-trial-p1"}, change: busy, want: "A job is running on the box."},
		"it does not answer": {change: func(w *world) { w.jobsDeaf = true }, want: "could not be asked whether a job is running"},
		"waited for": {o: stop.Options{Wait: true}, change: func(w *world) {
			busy(w)
			w.onSleep = func() { w.jobsRunning = nil }
		}, want: "a job is running; waiting", destroyed: true},
		"forced":                {o: stop.Options{Force: true}, change: busy, want: "jobs interrupted: pr-test-abc-1", destroyed: true},
		"no job service at all": {change: func(w *world) { w.jobsOff, w.jobsDeaf = true, true }, want: "destroyed Droplet 4009", destroyed: true},
	} {
		w, err := stopProduct(t, c.o, c.change)
		var deleted []string
		for _, e := range w.events {
			if strings.HasPrefix(e, "delete-") || strings.HasPrefix(e, "sweep") || e == "stop-file" || e == "pool-stop" {
				deleted = append(deleted, e)
			}
		}
		var want []string
		if c.destroyed {
			want = []string{"delete-droplet 4009"} // the newer box of the name keeps the firewall
		}
		if errors.Is(err, stop.ErrRefused) == c.destroyed || !strings.Contains(w.said(), c.want) || !slices.Equal(deleted, want) {
			t.Errorf("%s: %v, said %q, events %v", name, err, w.said(), w.events)
		}
	}
}
