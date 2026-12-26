package stop_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
)

// A serving trial is stopped as the live box is, not under a running landing, and its daemon is stopped before its pods
// are swept, all by its own name and logins.
func TestAServingTrialsStopAsksForItsLandingAndStopsItsDaemon(t *testing.T) {
	const serving = "factory-trial-t1"
	w := newWorld(t)
	w.droplets, w.fws = []cloud.Droplet{w.droplet(liveName, 4001), w.droplet(serving, 4002)}, []cloud.Firewall{{ID: "fw-" + serving, Name: serving}}
	folder := filepath.Join(w.home, "creds", "trials", serving)
	if err := cibox.MarkServing(folder, true); err != nil {
		t.Fatal(err)
	}
	w.logins[folder] = &login{host: trialIP, pod: "factory-trialpods-t1-", landing: "factory-trialci-t1-"}
	w.landings = []string{"running"}
	deps := w.deps(folder)
	deps.Box = boxtest.Central(t)
	if err := stop.Run(context.Background(), deps, stop.Options{Name: serving}); err != stop.ErrRefused || w.has("delete-droplet 4002") || !w.has("landing-asked "+trialIP) {
		t.Fatalf("a stop under a landing: %v, %v, %s", err, w.events, w.said())
	}
	w.events, w.landings = nil, []string{"idle"}
	if err := stop.Run(context.Background(), deps, stop.Options{Name: serving}); err != nil {
		t.Fatal(err, w.said())
	}
	if !w.eventsIn("stop-file", "jobs-stop", "systemctl stop factory-daemon", "systemctl stop factory-pool", "sweep /creds/trials/"+serving, "delete-droplet 4002") ||
		w.has("delete-droplet 4001") || !strings.Contains(w.said(), "stop --product") {
		t.Errorf("a serving trial's stop: %v\n%s", w.events, w.said())
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("its folder stays: %v", err)
	}
}
