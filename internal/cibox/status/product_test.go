package status_test

import (
	"context"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
)

// byName is DigitalOcean with the Droplets of each name.
type byName map[string]cloud.Droplet

func (c byName) Droplets(_ context.Context, name string) ([]cloud.Droplet, error) {
	if d, up := c[name]; up {
		return []cloud.Droplet{d}, nil
	}
	return nil, nil
}
func (byName) Size(context.Context, string) (cloud.Size, error) {
	return cloud.Size{PriceHourly: 0.00893}, nil
}

// A product box's status is its Droplet, the Factory release it is on, its jobs and its swap. A central Droplet's lines
// are followed by each of its product boxes, up or off, whether or not it is up itself.
func TestAProductBoxHasItsLinesAndTheCentralDropletListsIt(t *testing.T) {
	const upLine = ": up (active), s-1vcpu-1gb in ams3, since 2026-12-07T10:30:00Z, up 1 h 30 min, cost so far $0.0134 ($0.00893 an hour)"
	central := boxtest.Central(t)
	r := newRig(t)
	r.deps.Box = central.ProductBoxOf(central.Central.Products[0])
	r.deps.Cloud = byName{"example-product": up("example-product")}
	r.deps.Tailnet = fakeTailnet{status: peers("example-product")}
	r.box.answers = []answer{
		{"/srv/factory/daemon/tools.json", ok(`{"package":"v1.0.0","package_failure":{"package":"v1.1.0","at":"2026-12-07T11:00:00+00:00","reason":"set-up failed (1): no"}}`)},
		{"job-runner", ok(`{"v":1,"ok":true,"jobs":[]}`)},
		{"/proc/meminfo", ok("SwapTotal:       0 kB\nSwapFree:        0 kB\n")},
	}
	check(t, r.run("example-product"), []string{
		"example-product" + upLine,
		"release: Factory package v1.0.0; Factory package v1.1.0 failed at 2026-12-07T11:00:00+00:00: set-up failed (1): no",
		"jobs: none",
		"swap: none",
	})
	r.deps.Cloud = byName{}
	check(t, r.run("example-product"), []string{"example-product: off, `ci-box start --product example-product` starts it"})

	r = newRig(t)
	r.deps.Box = central
	r.deps.Cloud = byName{"example-product": up("example-product")}
	check(t, r.run("example-factory"), []string{"example-factory: down", "product box example-product (acme/project)" + upLine})

	r.deps.Cloud = byName{"example-factory": up("example-factory")}
	r.deps.Tailnet = fakeTailnet{status: peers("another")}
	check(t, r.run("example-factory"), []string{"example-factory" + upLine, "product box example-product (acme/project): off, `ci-box start --product example-product` starts it"})

	// Up, its sweep lines are each product's: what the daemon noted it runs, with the records below the product's place.
	r.deps.Tailnet = fakeTailnet{status: peers("example-factory")}
	r.deps.Sweeps = fakeSweeps{"sweeps-of/full-suite": {{"result": "green", "started": "2026-12-06T03:00:00+00:00"}}}
	central.Central.Products[0].LogPrefix = "sweeps-of"
	r.box.answers = []answer{{"/srv/factory/products/acme/project/queue/schedules.json",
		ok(`[{"Name":"full-suite","Days":2,"Task":"suite"},{"Name":"downloads","Days":0,"Task":"check:downloads"}]`)}}
	got := r.run("example-factory")
	check(t, got[2:4], []string{"full-suite (acme/project): last 2026-12-06 green, next due 2026-12-08 (when the target moves)", "downloads (acme/project): off (to run it, give SWEEP_DOWNLOADS_DAYS its days: `ci-box settings set SWEEP_DOWNLOADS_DAYS=N`)"})
}
