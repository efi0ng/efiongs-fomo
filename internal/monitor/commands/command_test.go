package commands

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// sample is a Monitor that lists two projects, "acme" first, and whose box file lies in the folder "ops", which is no listed project.
func sample(goos string, present ...string) Resolver {
	root := filepath.Join(string(filepath.Separator), "work")
	acme, bolt := filepath.Join(root, "acme"), filepath.Join(root, "bolt")
	return Resolver{
		Exe: filepath.Join(root, "monitor"), Settings: filepath.Join(root, "monitor.toml"), Logs: filepath.Join(root, "logs"),
		Checkouts: map[string]string{"acme": acme, "bolt": bolt}, DropProject: "acme", ProductBoxes: []string{"sample-acme", "sample-beta"}, BoxFile: filepath.Join(root, "ops", "box.toml"), GOOS: goos, NeedLauncher: goos != "windows",
		Names: sources.PodNamesOf(&project.Box{Pods: []project.Pod{{Kind: "session", Begin: "acme-dev-"}, {Kind: "landing", Begin: "acme-ci-"},
			{Kind: "session", Begin: "bolt-dev-"}}}),
		Exists: func(path string) bool { return slices.Contains(present, path) },
	}
}

func launcherOf(project string) string {
	return filepath.Join(string(filepath.Separator), "work", project, ".fomo-bin", "fomo")
}

// Claim 1: each button gives its exact command line, folder and time limit; the Droplet's buttons run in the box file's folder, a drop of one of
// its pods in the first listed project's checkout, and no command line carries a secret.
func TestEachButtonRunsItsExactCommandLineFromItsProjectsCheckoutWithItsLimit(t *testing.T) {
	r := sample("linux")
	acme := filepath.Join(string(filepath.Separator), "work", "acme")
	ops := filepath.Join(string(filepath.Separator), "work", "ops")
	exe, settingsFile, logs, box := r.Exe, r.Settings, r.Logs, r.BoxFile
	for _, c := range []struct {
		id      string
		program string
		args    []string
		dir     string
		limit   time.Duration
	}{
		{"start:droplet", launcherOf("ops"), []string{"ci-box", "start", "--box", box}, ops, 3 * time.Hour},
		{"stop:droplet", launcherOf("ops"), []string{"ci-box", "stop", "--box", box, "--wait"}, ops, 90 * time.Minute},
		{"stop_after:droplet", launcherOf("ops"), []string{"ci-box", "stop", "--box", box, "--wait"}, ops, 90 * time.Minute},
		{"stop_now:droplet", launcherOf("ops"), []string{"ci-box", "stop", "--box", box, "--force"}, ops, 20 * time.Minute},
		{"stop_start:droplet", exe, []string{"stop-start", "--logs", logs, "--launcher", launcherOf("ops"), "--box", box}, ops, 20 * time.Minute},
		{"drop:acme-dev-ab12", launcherOf("acme"), []string{"dev-pod", "drop", "--json", "acme-dev-ab12"}, acme, 40 * time.Minute},
		{"drop_force:bolt-dev-1", launcherOf("acme"), []string{"dev-pod", "drop", "--json", "--force", "bolt-dev-1"}, acme, 40 * time.Minute},
		{"remove:runpod:p-1", exe, []string{"remove", "--settings", settingsFile, "runpod", "p-1"}, logs, 10 * time.Minute},
		{"remove:vastai:123456", exe, []string{"remove", "--settings", settingsFile, "vastai", "123456"}, logs, 10 * time.Minute},
		{"start:box:sample-acme", launcherOf("ops"), []string{"ci-box", "start", "--box", box, "--product", "sample-acme"}, ops, 3 * time.Hour},
		{"stop:box:sample-beta", launcherOf("ops"), []string{"ci-box", "stop", "--box", box, "--product", "sample-beta", "--wait"}, ops, 90 * time.Minute},
		{"stop_now:box:sample-acme", launcherOf("ops"), []string{"ci-box", "stop", "--box", box, "--product", "sample-acme", "--force"}, ops, 20 * time.Minute},
	} {
		got, err := r.Command(c.id)
		want := Command{Program: c.program, Args: c.args, Dir: c.dir, Limit: c.limit}
		if c.dir == ops {
			want.BoxSystem = "linux"
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s runs %+v (%v), want %+v", c.id, got, err, want)
		}
		// a limit never ends a command before its own wait would: ci-box stop --wait waits up to 60 minutes
		if slices.Contains(got.Args, "--wait") && got.Limit <= 60*time.Minute {
			t.Errorf("%s may run %v, less than the wait it makes", c.id, got.Limit)
		}
	}
	for _, id := range []string{"", "install:tools-v1.0.0", "deploy:v1.4.0", "release:production", "restart:monitor", "stop:daemon", "start:daemon", "stop:nobody", "start_droplet", "stop_now:",
		"remove:runpod", "remove:runpod:", "remove:nowhere:p1", "remove:runpod:p1 --x", "remove:runpod:a&calc", "signin:claude",
		"start:box:", "stop:box:sample-gamma", "start:box:sample-gamma", "stop_now:box:sample-acme --force", "stop:box:droplet", "stop_start:box:sample-acme", "stop_after:box:sample-acme", "stop:sample-acme",
		"drop:", "drop:acme-dev-AB", "drop:acme-dev-1 --x", "drop_force:acme-dev-1&calc", "drop:other-dev-1"} {
		if got, err := r.Command(id); err == nil {
			t.Errorf("%s runs %+v: a button this window has no command for must run nothing", id, got)
		}
	}
	noBox := r
	noBox.DropProject, noBox.BoxFile = "", ""
	for _, id := range []string{"start:droplet", "start:box:sample-acme", "stop:box:sample-acme", "drop:acme-dev-1", "drop_force:acme-dev-1"} {
		if got, err := noBox.Command(id); err == nil {
			t.Errorf("with no box file %s runs %+v", id, got)
		}
	}
}

// The wrapper line is the Monitor's own program, hidden command first; its limit in whole seconds.
func TestTheWrappedCommandLineIsTheMonitorsOwnProgramWithTheLimitAndNoOtherCommand(t *testing.T) {
	r := sample("linux")
	c, _ := r.Command("stop:droplet")
	program, args := c.Wrapped(r.Exe)
	if want := []string{"detached", "--timeout", "5400", "--", launcherOf("ops"), "ci-box", "stop", "--box", r.BoxFile, "--wait"}; program != r.Exe || !slices.Equal(args, want) {
		t.Errorf("wrapped %q %q, want %q", program, strings.Join(args, " "), strings.Join(want, " "))
	}
}

// The Droplet's buttons are offered only where the box file's folder holds the launcher, on Windows and the Mac, whatever the listed
// projects hold; a project's button needs its launcher on the Mac only, and a machine's Remove needs none.
func TestTheDropletsButtonsNeedTheBoxFoldersLauncherAndAProjectsButtonNeedsItsOnTheMac(t *testing.T) {
	droplet := []string{"start:droplet", "stop:droplet", "stop_after:droplet", "stop_now:droplet", "stop_start:droplet",
		"start:box:sample-acme", "stop:box:sample-acme", "stop_now:box:sample-beta"}
	drops := []string{"drop:acme-dev-1", "drop:bolt-dev-1", "drop_force:bolt-dev-1"}
	for _, goos := range []string{"darwin", "windows"} {
		// Windows names its launcher otherwise.
		file := func(folder string) string {
			r := sample(goos)
			return r.launcherIn(filepath.Join(string(filepath.Separator), "work", folder))
		}
		box, acme, none := sample(goos, file("ops")), sample(goos, file("acme")), sample(goos)
		for _, id := range droplet {
			if !box.Runs(id) || acme.Runs(id) || none.Runs(id) {
				t.Errorf("%s: %s runs %v with the box folder's launcher, %v with a project's only, %v with none", goos, id, box.Runs(id), acme.Runs(id), none.Runs(id))
			}
		}
		for _, id := range drops {
			if windows := goos == "windows"; !acme.Runs(id) || box.Runs(id) != windows || none.Runs(id) != windows {
				t.Errorf("%s: %s runs %v with the first project's launcher, %v with the box folder's, %v with none", goos, id, acme.Runs(id), box.Runs(id), none.Runs(id))
			}
		}
		unlisted := none
		unlisted.Checkouts, unlisted.DropProject, unlisted.BoxFile = map[string]string{}, "", ""
		for name, r := range map[string]Resolver{"no launcher": none, "no listed project or box file": unlisted} {
			for _, id := range []string{"remove:runpod:p1", "remove:vastai:123456"} {
				if !r.Runs(id) {
					t.Errorf("%s with %s does not run %s", goos, name, id)
				}
			}
			for _, id := range []string{"remove:elsewhere:p1", "remove:runpod", "signin:claude", "deploy:v1"} {
				if r.Runs(id) {
					t.Errorf("%s with %s runs %s, which has no command", goos, name, id)
				}
			}
		}
	}
}

// A button of a project that names an identity starts with it, the Monitor's own commands and a project with none with nothing added. The
// Droplet's buttons start without the identity and the file pointers the Monitor inherited, on Windows in any case of letters.
func TestADropStartsWithItsProjectsIdentityAndTheDropletsButtonsWithoutAnyInheritedOne(t *testing.T) {
	inherited := []string{secretfile.IdentityKey, secretfile.SecretsPointer, secretfile.SettingsPointer}
	for _, name := range inherited {
		t.Setenv(name, "monitor-own")
	}
	t.Setenv("KEPT_BY_ALL", "yes")
	r := sample("linux")
	r.Identities = map[string]string{"acme": "agent-one"}
	for _, id := range []string{"start:droplet", "stop:droplet", "stop_after:droplet", "stop_now:droplet", "stop_start:droplet",
		"start:box:sample-acme", "stop:box:sample-acme", "stop_now:box:sample-acme"} {
		c, err := r.Command(id)
		if err != nil {
			t.Fatal(err)
		}
		env := c.Environ()
		if !slices.Contains(env, "KEPT_BY_ALL=yes") || slices.ContainsFunc(env, func(entry string) bool {
			name, _, _ := strings.Cut(entry, "=")
			return slices.Contains(inherited, name)
		}) {
			t.Errorf("%s: its environment is not the Monitor's without the three names", id)
		}
	}
	for _, id := range []string{"drop:acme-dev-1", "drop_force:acme-dev-1"} {
		c, err := r.Command(id)
		if err != nil {
			t.Fatal(err)
		}
		if env := c.Environ(); len(env) == 0 || env[len(env)-1] != "FOMO_IDENTITY=agent-one" {
			t.Errorf("%s: does not end its environment with the project's identity", id)
		}
	}
	mixed := []string{"Fomo_Identity=a", "Secrets_Files=b", "settings_file=c", "Path=p"}
	for goos, want := range map[string][]string{"windows": {"Path=p"}, "darwin": mixed} {
		if got := BoxEnviron(mixed, goos); !slices.Equal(got, want) {
			t.Errorf("%s: %q is left of %q, want %q", goos, got, mixed, want)
		}
	}
	noIdentity := sample("linux")
	noIdentity.DropProject = "bolt"
	for _, id := range []string{"drop:bolt-dev-1", "remove:runpod:p", "update:auto"} {
		c, err := noIdentity.Command(id)
		if err != nil {
			t.Fatal(err)
		}
		if c.Environ() != nil {
			t.Errorf("%s: got an environment of its own", id)
		}
	}
}
