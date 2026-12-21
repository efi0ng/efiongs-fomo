package accounthooks_test

import (
	"os"
	"path/filepath"
	"strings"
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
	if setup, err := hooks.Named(accounthooks.Setup); err != nil || setup.For("windows") != "Write-Host setup" || setup.For("linux") != "" {
		t.Errorf("setup: %+v, %v", setup, err)
	}
	if _, err := hooks.Named("nothing"); err == nil {
		t.Error("a hook that is none was found")
	}
}

// A product's extra folders are read for each system; a folder that is no absolute plain path of its system, and a key of
// [account] that is none, are refused by name.
func TestTheProductsFoldersAreReadForEachSystemAndBadOnesAreRefused(t *testing.T) {
	h, err := accounthooks.Parse("[account]\nfolders = { linux = [\"/data/lib\"], windows = ['D:\\lib', 'D:/more'] }\n")
	if err != nil || h.Folders.For("linux")[0] != "/data/lib" || len(h.Folders.For("windows")) != 2 || h.Folders.For("windows")[0] != `D:\lib` {
		t.Fatalf("folders: %+v, %v", h.Folders, err)
	}
	for want, text := range map[string]string{
		`account.folders.linux: "lib"`:               "[account.folders]\nlinux = [\"lib\"]\n",
		`account.folders.linux: "/a/../b"`:           "[account.folders]\nlinux = [\"/a/../b\"]\n",
		`account.folders.windows: "/data"`:           "[account.folders]\nwindows = [\"/data\"]\n",
		`account.folders.windows: "D:\\lib\\"`:       "[account.folders]\nwindows = ['D:\\lib\\']\n",
		`account.folders.windows: "C:\\work:stream"`: "[account.folders]\nwindows = ['C:\\work:stream']\n",
		`unknown key "account.folder"`:               "[account]\nfolder = 1\n",
		`unknown key "account.folders.macos"`:        "[account.folders]\nmacos = []\n",
	} {
		if _, err := accounthooks.Parse(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
