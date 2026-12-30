package launch

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// The words take the box file's product boxes only where its central Droplet is the Monitor's. Its buttons then run from the box file's folder, and
// a pod's Drop from the first listed project's checkout. A box file that cannot be read is told to the readings, not taken as none.
func TestTheBoxFilesProductBoxesReachTheWordsOnlyForItsOwnDroplet(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	boxFile := filepath.Join(dir, "central.toml")
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{boxFile: boxtest.CentralText, machine: "box_file = '" + boxFile + "'\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(path, err)
		}
	}
	box := boxtest.Central(t)
	checkout := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkout, "factory.toml"), []byte("[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	listed := []settings.Project{{Name: "alpha", Repository: "example-org/alpha", Checkout: checkout, Landing: new(bool)}}
	for droplet, want := range map[string]string{box.Droplet.Name: box.Droplet.Name, "another-droplet": ""} {
		w := wire(settings.Settings{Droplet: droplet, Projects: listed}, Config{}, "monitor", filepath.Join(dir, "logs"), dir)
		runsFrom, file := "", ""
		if want != "" {
			runsFrom, file = "alpha", boxFile
		}
		if w.setup.BoxProject != runsFrom || w.commands.DropProject != runsFrom || w.commands.BoxFile != file {
			t.Errorf("%s: the merge row takes %q, a Drop runs from %q and the Droplet's buttons from %q", droplet, w.setup.BoxProject, w.commands.DropProject, w.commands.BoxFile)
		}
		var products []string
		if want != "" {
			products = []string{box.Central.Products[0].Box}
		}
		if want != "" && (!slices.Equal(w.commands.ProductBoxes, products) || w.setup.BoxOf[strings.ToLower(box.Central.Products[0].Repo)] != products[0]) {
			t.Errorf("%s: the commands' boxes %q, the repositories' %v", droplet, w.commands.ProductBoxes, w.setup.BoxOf)
		}
		if w.setup.CentralBox != want || !slices.Equal(w.setup.ProductBoxes, products) {
			t.Errorf("%s: central %q, product boxes %q", droplet, w.setup.CentralBox, w.setup.ProductBoxes)
		}
	}
	if err := os.WriteFile(boxFile, []byte("not a box file"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := wire(settings.Settings{Droplet: box.Droplet.Name}, Config{}, "monitor", filepath.Join(dir, "logs"), dir)
	i := slices.IndexFunc(w.sources, func(s sources.Scheduled) bool { return s.Source.Name() == "pod_records" })
	if i < 0 || !sources.ReadSafely(w.sources[i].Source).CantTell {
		t.Error("an unreadable box file does not read \"can't tell\"")
	}
}

// The Droplet's buttons need no listed project that can be read. Where the box file's folder has no launcher they are not offered: the
// Monitor's log says why, once at startup, and the window says nothing.
func TestTheDropletsButtonsNeedOnlyTheBoxFoldersLauncherAndOnlyTheLogSaysItIsMissing(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	ops := filepath.Join(dir, "ops")
	boxFile := filepath.Join(ops, "central.toml")
	monitorFile := filepath.Join(dir, "monitor.toml")
	for path, text := range map[string]string{
		boxFile: boxtest.CentralText, machine: "box_file = '" + boxFile + "'\n",
		// The one listed project has no checkout.
		monitorFile: "droplet = \"" + boxtest.Central(t).Droplet.Name + "\"\n[[project]]\nname = \"alpha\"\nrepository = \"example-org/alpha\"\ncheckout = \"" +
			filepath.ToSlash(filepath.Join(dir, "none")) + "\"\nlanding = false\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(path, err)
		}
	}
	const line = "Start and Stop are not offered"
	for _, present := range []bool{false, true} {
		if present {
			path := filepath.Join(ops, launcher.BinDir, launcher.Name(runtime.GOOS))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil || os.WriteFile(path, nil, 0o755) != nil {
				t.Fatal(path, err)
			}
		}
		state := t.TempDir()
		m := newMonitor(Config{SettingsPath: monitorFile, Env: settings.Env{Home: dir}, Version: "v0.0.0"}, state)
		logged, _ := os.ReadFile(filepath.Join(state, "logs", "monitor.log"))
		if got := strings.Count(string(logged), line); got != map[bool]int{false: 1, true: 0}[present] {
			t.Errorf("launcher there %v: the log has the line %d times:\n%s", present, got, logged)
		}
		if shown := m.app.Model().Error; strings.Contains(shown, line) || !strings.Contains(shown, "alpha") {
			t.Errorf("launcher there %v: the window says %q, want only the project it cannot read", present, shown)
		}
		if m.w.commands.BoxFile != boxFile || m.w.commands.Runs("start:droplet") != present {
			t.Errorf("launcher there %v: Start runs from %q: %v", present, m.w.commands.BoxFile, m.w.commands.Runs("start:droplet"))
		}
	}
}
