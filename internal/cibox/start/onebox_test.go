package start_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// What follows is the one box's, and goes with it.

const oneBoxPool = `prefix = "example-pool-"
max_pods = 9
lease_minutes = 15
idle_minutes = 5
backstop_minutes = 15

[broker]
listen = "@TAILNET_IP@:4222"
url = "nats://@TAILNET_IP@:4222"
credentials_file = "@CREDENTIALS_FILE@"

[rental]
public_keys = ["@AGENT_PUBLIC_KEY@"]

[[rental.providers]]
name = "one"
key_env = "POOL_KEY"
cards = ["x"]

[dev]
name_prefix = "example-dev-"

[landing]
reserve = 1
name_prefix = "example-landing-"
`

// oneBoxWorld is a computer with a project's one box.
func oneBoxWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	b := boxtest.Box(t)
	b.Landing = landing.Settings{BotLogin: "example-bot[bot]", DeployKey: "/srv/box/.ssh/deploy", DeployKeyProof: "/etc/box-deploy.sha256"}
	w.box, w.root, w.originHead = b, b.Root, "master"
	w.write(filepath.Join(w.root, "tools/box/pod-pool.toml"), oneBoxPool)
	w.write(filepath.Join(w.root, "tools/cistore.toml"), "[keys]\nbucket = \"BUCKET_NAME\"\n")
	w.write(w.deployKey(), deployText)
	w.values["POOL_KEY"], w.values["LOG_KEY"] = poolSecret, logSecret
	return w
}

// The one box's start reads its branch from the origin and its pool settings from the project; a central Droplet's asks
// for neither.
func TestTheOneBoxStartIsRefusedWithoutADefaultBranchOrPoolSettings(t *testing.T) {
	for name, c := range map[string]struct {
		change func(w *world)
		want   string
	}{
		"no default branch": {func(w *world) { w.originHead = "" }, "No --target given, and the default branch of " + originURL + " cannot be read: origin reports no default branch; give --target."},
		"no pool settings":  {func(w *world) { os.Remove(filepath.Join(w.root, "tools/box/pod-pool.toml")) }, "tools/box/pod-pool.toml cannot be read"},
	} {
		w := oneBoxWorld(t)
		c.change(w)
		if err := w.run(w.deps(), start.Options{}); !errors.Is(err, start.ErrRefused) || !strings.Contains(w.said(), c.want) || len(w.mutations()) > 0 {
			t.Errorf("%s: %v, said %q, made %v", name, err, w.said(), w.mutations())
		}
	}
}
