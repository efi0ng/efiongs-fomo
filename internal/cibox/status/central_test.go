package status_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
)

// A central box's status needs its box file alone: the log store's key names, the services and the job folders are the Factory's.
func TestACentralTrialsStatusComesFromItsBoxFileAlone(t *testing.T) {
	r := newRig(t)
	r.deps.Box = boxtest.Central(t)
	r.deps.Cloud = fakeCloud{droplets: []cloud.Droplet{up("factory-trial-t1")}}
	r.deps.Tailnet = fakeTailnet{status: peers("factory-trial-t1")}
	r.box.answers = []answer{
		{"is-active factory-cistore", ok("state=active\nbin=yes\nseed=yes\nnames\nPOD_OAUTH_ID\nPOD_OAUTH_SECRET\nCI_STORE_ENDPOINT\nCI_STORE_BUCKET\nCI_STORE_WRITE_KEY_ID\n")},
		{"/srv/factory/.config/efiongs-fomo-ci/job-runner.toml", ok(`{"v":1,"ok":true,"jobs":[]}`)},
		{"/proc/meminfo", ok("SwapTotal:       0 kB\nSwapFree:        0 kB\n")},
	}
	check(t, r.run("factory-trial-t1"), []string{
		"factory-trial-t1: up (active), s-1vcpu-1gb in ams3, since 2026-12-07T10:30:00Z, up 1 h 30 min, cost so far $0.0134 ($0.00893 an hour)",
		"serve: running",
		"bucket key: missing CI_STORE_WRITE_SECRET (landings go on without the record)",
		"jobs: none",
		"swap: none",
		"broker: answers",
		"pool: no login on this PC",
	})

	// A trial that serves shows what a live box does: what it lands, its tooling and its schedules.
	r.deps.Serving = true
	said := r.run("factory-trial-t1")
	for _, want := range []string{"serves: its daemon lands acme/project and answers reviews for acme/factory", "tooling: ", "sweeps (acme/project): "} {
		if !strings.Contains(strings.Join(said, "\n"), want) {
			t.Errorf("a serving trial's status lacks %q:\n%s", want, strings.Join(said, "\n"))
		}
	}
}
