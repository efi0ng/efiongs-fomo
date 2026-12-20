package live_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/live"
)

const savedPool = `prefix = "example-pool-"
max_pods = 3
lease_minutes = 15
idle_minutes = 5
backstop_minutes = 15

[broker]
listen = "100.64.0.7:4222"
url = "nats://100.64.0.7:4222"
credentials_file = "/tmp/monitor.json"

[rental]
public_keys = ["ssh-ed25519 AAAA"]

[[rental.providers]]
name = "runpod"
key_env = "POOL_KEY"

[landing]
reserve = 1
name_prefix = "example-landing-"
`

// The sweep runs the pinned program on the saved settings with the providers' keys in its environment and never on its command line, and says which
// pods went.
func TestSweepGivesTheProvidersKeysInTheEnvironmentOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pod-pool.toml"), []byte(savedPool), 0o600); err != nil {
		t.Fatal(err)
	}
	var args, env []string
	p := live.PoolLogin{Folder: dir, File: "pod-pool.toml",
		Values:  func(name string) string { return map[string]string{"POOL_KEY": "sentinel-key", "OTHER": "no"}[name] },
		Program: func() (string, error) { return "/cache/pod-pool", nil },
		Exec: func(_ context.Context, program string, a, e []string) (string, int) {
			args, env = append([]string{program}, a...), e
			return "removed example-pool-1\nremoved example-landing-2\n", 0
		}}
	removed, err := p.Sweep(context.Background())
	if err != nil || !slices.Equal(removed, []string{"example-pool-1", "example-landing-2"}) {
		t.Fatalf("%v %v", removed, err)
	}
	if strings.Contains(strings.Join(args, " "), "sentinel-key") || !slices.Equal(env, []string{"POOL_KEY=sentinel-key"}) || args[1] != "sweep" {
		t.Errorf("args %q env %q", args, env)
	}
	pod, landing, err := p.Prefixes()
	if err != nil || pod != "example-pool-" || landing != "example-landing-" {
		t.Errorf("prefixes %q %q %v", pod, landing, err)
	}
	p.Exec = func(context.Context, string, []string, []string) (string, int) {
		return "provider said sentinel-reply", 3
	}
	if _, err := p.Sweep(context.Background()); err == nil || err.Error() != "exit 3" {
		t.Errorf("a failed sweep: %v", err)
	}
}
