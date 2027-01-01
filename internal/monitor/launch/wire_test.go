package launch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/update"
)

// Claim 1: a project's identity in monitor.toml reaches the button resolver and the update's project list, and a project with none has none.
func TestAProjectsIdentityInTheSettingsReachesTheButtonsAndTheUpdate(t *testing.T) {
	dir := t.TempDir()
	// wire reads the box file this computer's machine file names: a home and config folders of the test's own hold none.
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "AppData", "LOCALAPPDATA"} {
		t.Setenv(name, dir)
	}
	text := ""
	for _, name := range []string{"alpha", "beta"} {
		checkout := filepath.Join(dir, name)
		if err := os.MkdirAll(checkout, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(checkout, "factory.toml"), []byte("[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		text += "[[project]]\nname = \"" + name + "\"\nrepository = \"example-org/" + name + "\"\ncheckout = \"" + filepath.ToSlash(checkout) + "\"\nlanding = false\n"
		if name == "alpha" {
			text += "identity = \"agent-one\"\n"
		}
	}
	file := filepath.Join(dir, "monitor.toml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(file, settings.Env{Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	w := wire(s, Config{SettingsPath: file}, "monitor", filepath.Join(dir, "logs"), dir)
	if len(w.problems) != 0 {
		t.Fatalf("problems: %v", w.problems)
	}
	if got := w.commands.Identities; got["alpha"] != "agent-one" || got["beta"] != "" {
		t.Errorf("the resolver's identities are %v", got)
	}
	projects, err := update.Projects(s)
	if err != nil {
		t.Fatal(err)
	}
	if projects[0].Identity != "agent-one" || projects[1].Identity != "" {
		t.Errorf("the update's projects have identities %q and %q", projects[0].Identity, projects[1].Identity)
	}
}
