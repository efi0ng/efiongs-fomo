package target_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// placeFakeLauncher copies this test binary to the clone's .fomo-bin, as `install` places the launcher there.
func placeFakeLauncher(self, dir string) {
	name := "fomo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if data, err := os.ReadFile(self); err == nil {
		os.MkdirAll(filepath.Join(dir, ".fomo-bin"), 0o755)
		os.WriteFile(filepath.Join(dir, ".fomo-bin", name), data, 0o755)
	}
}

// Claim 3: a product with a [hooks] table gets its hooks after every product's setup hook, and one without gets none.
func TestTheHooksAreTurnedOnAfterEveryProductSSetupHook(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.hooks = true
		e.product("alpha", true, false)
		e.hooks = false
		e.product("beta", false, false)
		res, events, err := e.run()
		if err != nil || len(res.Failed) != 0 {
			t.Fatalf("set-up: %v, failed %q, events %q", err, res.Failed, events)
		}
		on := index(events, "alpha: hooks: on in ")
		if on < 0 || on < index(events, "out: hook in beta") {
			t.Errorf("alpha's hooks are on at %d: %q", on, events)
		}
		for _, ev := range events {
			if strings.HasPrefix(ev, "beta: hooks:") {
				t.Errorf("beta has no [hooks] table: %q", ev)
			}
		}
	})
}
