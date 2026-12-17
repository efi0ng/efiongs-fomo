package accounthooks_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/accounthooks"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const factoryFile = `
[agents]
package = "1.2.3"
[plan]
worktrees = "../w"
base = "main"
[account.session_before]
windows = "Write-Host before"
linux = "echo before"
[account.session_after]
linux = "echo after"
[account.setup]
windows = "Write-Host setup"
`

// Claim 9: the hooks table in a product's factory.toml breaks neither `fomo-agents` nor `plan`, which keep reading their own
// tables, and the hooks come out per operating system (setup is accepted and not a hook the launcher runs).
func TestAFactoryFileWithTheHooksTableIsStillReadByTheOtherTools(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte(factoryFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := agentconf.Parse(factoryFile); err != nil {
		t.Errorf("fomo-agents: %v", err)
	}
	if p, err := planconf.Load(dir); err != nil || p.Base != "main" {
		t.Errorf("plan: %+v, %v", p, err)
	}
	hooks, err := accounthooks.Read(filepath.Join(dir, "factory.toml"))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := hooks.Named(accounthooks.SessionBefore)
	after, _ := hooks.Named(accounthooks.SessionAfter)
	if before.For("windows") != "Write-Host before" || before.For("linux") != "echo before" || after.For("windows") != "" || after.For("linux") != "echo after" {
		t.Errorf("hooks: %+v, %+v", before, after)
	}
	if _, err := hooks.Named("setup"); err == nil {
		t.Error("the launcher may run setup")
	}
}
