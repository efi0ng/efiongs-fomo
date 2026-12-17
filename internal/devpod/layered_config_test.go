package devpod_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

const todaysFile = `
ssh_key_file = "~/.ssh/dev-pod"
pool_ssh_key_file = "/keys/pool"
work_user = "agent"
wait_minutes = 10
idle_minutes = 30
repos = ["/home/agent/project"]
idle_ignore = ["bash", "sshd"]
setup_seconds = 600
update_seconds = 300
[commands]
setup = "setup-cmd"
[pool]
url = "nats://broker.example:4222"
credentials_file = "/c/agent.json"
monitor_credentials_file = "/c/monitor.json"
`

// A project file of today's form, with no machine file at the default path and none of the new keys, loads and reaches the
// pool with the one request it made before: the pod is asked for, set up and confirmed.
func TestTodaysProjectFileNeedsNoMachineFile(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"AppData", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(v, dir)
	}
	file := filepath.Join(dir, "dev-pod.toml")
	if err := os.WriteFile(file, []byte(todaysFile), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(config.Source{Project: file})
	if err != nil || len(cfg.Notes) != 0 {
		t.Fatalf("load: %v, notes %q", err, cfg.Notes)
	}
	r := newRig()
	r.cfg = cfg
	if _, err := r.up(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.pool.requests) != 1 || r.pool.renews != 1 || !has(r.pod.calls, 0, "setup-cmd") {
		t.Errorf("requests %d, renews %d", len(r.pool.requests), r.pool.renews)
	}
}
