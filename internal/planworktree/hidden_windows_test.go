package planworktree

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The source .env is hidden on Windows: a copy would make a hidden file that cannot be reopened for writing, so the
// tool writes a new one.
func TestNewFromAHiddenSourceEnv(t *testing.T) {
	p, cfg := fixture(t)
	cfg.Copy = nil
	if out, err := exec.Command("attrib", "+h", filepath.Join(p.Main, ".env")).CombinedOutput(); err != nil {
		t.Fatalf("attrib: %v\n%s", err, out)
	}
	tree, err := New(Options{Main: p.Main, Plan: "hidden", Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if got := envKeys(t, filepath.Join(tree, ".env")); got["APP_PORT"] != "8080" || got["API_TOKEN"] != "" {
		t.Fatalf(".env keys %v", got)
	}
}
