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

// sample is a Monitor that lists two projects; only "acme" has the Droplet's box.
func sample(goos string, present ...string) Resolver {
	root := filepath.Join(string(filepath.Separator), "work")
	acme, bolt := filepath.Join(root, "acme"), filepath.Join(root, "bolt")
	return Resolver{
		Exe: filepath.Join(root, "monitor"), Settings: filepath.Join(root, "monitor.toml"), Logs: filepath.Join(root, "logs"),
		Checkouts: map[string]string{"acme": acme, "bolt": bolt}, BoxProject: "acme", GOOS: goos, NeedLauncher: goos != "windows",
		Names: sources.PodNamesOf(&project.Box{Pods: []project.Pod{{Kind: "session", Begin: "acme-dev-"}, {Kind: "landing", Begin: "acme-ci-"},
			{Kind: "session", Begin: "bolt-dev-"}}}),
		Exists: func(path string) bool { return slices.Contains(present, path) },
	}
}

func launcherOf(project string) string {
	return filepath.Join(string(filepath.Separator), "work", project, ".fomo-bin", "fomo")
}

// Claim 1: each button gives its exact command line, checkout and time limit; the Droplet's buttons run in the checkout of the project whose
// box it is, a drop of one of its pods there too, and no command line carries a secret.
func TestEachButtonRunsItsExactCommandLineFromItsProjectsCheckoutWithItsLimit(t *testing.T) {
	r := sample("linux")
	acme := filepath.Join(string(filepath.Separator), "work", "acme")
	exe, settingsFile, logs := r.Exe, r.Settings, r.Logs
	for _, c := range []struct {
		id      string
		program string
		args    []string
		dir     string
		limit   time.Duration
	}{
		{"start:droplet", launcherOf("acme"), []string{"ci-box", "start"}, acme, 3 * time.Hour},
		{"stop:droplet", launcherOf("acme"), []string{"ci-box", "stop", "--wait"}, acme, 90 * time.Minute},
		{"stop_after:droplet", launcherOf("acme"), []string{"ci-box", "stop", "--wait"}, acme, 90 * time.Minute},
		{"stop_now:droplet", launcherOf("acme"), []string{"ci-box", "stop", "--force"}, acme, 20 * time.Minute},
		{"stop_start:droplet", exe, []string{"stop-start", "--logs", logs, "--launcher", launcherOf("acme")}, acme, 20 * time.Minute},
		{"drop:acme-dev-ab12", launcherOf("acme"), []string{"dev-pod", "drop", "--json", "acme-dev-ab12"}, acme, 40 * time.Minute},
		{"drop_force:bolt-dev-1", launcherOf("acme"), []string{"dev-pod", "drop", "--json", "--force", "bolt-dev-1"}, acme, 40 * time.Minute},
		{"remove:runpod:p-1", exe, []string{"remove", "--settings", settingsFile, "runpod", "p-1"}, logs, 10 * time.Minute},
		{"remove:vastai:123456", exe, []string{"remove", "--settings", settingsFile, "vastai", "123456"}, logs, 10 * time.Minute},
	} {
		got, err := r.Command(c.id)
		want := Command{Program: c.program, Args: c.args, Dir: c.dir, Limit: c.limit}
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
		"drop:", "drop:acme-dev-AB", "drop:acme-dev-1 --x", "drop_force:acme-dev-1&calc", "drop:other-dev-1"} {
		if got, err := r.Command(id); err == nil {
			t.Errorf("%s runs %+v: a button this window has no command for must run nothing", id, got)
		}
	}
	noBox := r
	noBox.BoxProject = ""
	for _, id := range []string{"start:droplet", "drop:acme-dev-1", "drop_force:acme-dev-1"} {
		if got, err := noBox.Command(id); err == nil {
			t.Errorf("with no box project %s runs %+v", id, got)
		}
	}
}

// The wrapper line is the Monitor's own program, hidden command first; its limit in whole seconds.
func TestTheWrappedCommandLineIsTheMonitorsOwnProgramWithTheLimitAndNoOtherCommand(t *testing.T) {
	r := sample("linux")
	c, _ := r.Command("stop:droplet")
	program, args := c.Wrapped(r.Exe)
	if want := []string{"detached", "--timeout", "5400", "--", launcherOf("acme"), "ci-box", "stop", "--wait"}; program != r.Exe || !slices.Equal(args, want) {
		t.Errorf("wrapped %q %q, want %q", program, strings.Join(args, " "), strings.Join(want, " "))
	}
}

// Claim 7: a Mac offers a project's button only where its checkout holds the launcher, and a machine's Remove always; Windows offers every button its readings put on offer.
func TestAMacRunsAButtonOnlyWithItsProjectsLauncherThereAndWindowsAlways(t *testing.T) {
	mac := sample("darwin", launcherOf("acme"))
	for id, want := range map[string]bool{
		"start:droplet": true, "stop_start:droplet": true, "stop_now:droplet": true,
		"drop:acme-dev-1": true, "drop:bolt-dev-1": true, "drop_force:bolt-dev-1": true,
		"remove:runpod:p1": true, "signin:claude": false, "deploy:v1": false,
	} {
		if got := mac.Runs(id); got != want {
			t.Errorf("the Mac with only acme's launcher runs %s: %v, want %v", id, got, want)
		}
	}
	// A drop runs from the box project's checkout, so only its launcher counts.
	other := sample("darwin", launcherOf("bolt"))
	for _, id := range []string{"start:droplet", "drop:acme-dev-1", "drop:bolt-dev-1", "drop_force:bolt-dev-1"} {
		if other.Runs(id) {
			t.Errorf("a Mac with no launcher in the box project's checkout runs %s", id)
		}
	}
	none := sample("darwin")
	for _, id := range []string{"start:droplet", "drop:acme-dev-1", "remove:elsewhere:p1", "remove:runpod"} {
		if none.Runs(id) {
			t.Errorf("a Mac with no launcher runs %s", id)
		}
	}
	unlisted := none
	unlisted.Checkouts, unlisted.BoxProject = map[string]string{}, ""
	for name, r := range map[string]Resolver{"no launcher": none, "no listed project": unlisted} {
		for _, id := range []string{"remove:runpod:p1", "remove:vastai:123456"} {
			if !r.Runs(id) {
				t.Errorf("a Mac with %s does not run %s", name, id)
			}
		}
	}
	if windows := sample("windows"); !windows.Runs("stop:droplet") || !windows.Runs("drop:bolt-dev-1") || windows.Runs("deploy:v1") {
		t.Error("Windows runs the buttons that have a command, launcher or not")
	}
}

// Claim 1: every button of a project that names an identity starts with it, the Monitor's own commands and a project with none with
// nothing added.
func TestEachButtonOfAProjectWithAnIdentityStartsWithItAndNoOtherDoes(t *testing.T) {
	t.Setenv(secretfile.IdentityKey, "monitor-own")
	r := sample("linux")
	r.Identities = map[string]string{"acme": "agent-one"}
	for _, id := range []string{"start:droplet", "stop:droplet", "stop_after:droplet", "stop_now:droplet", "stop_start:droplet", "drop:acme-dev-1", "drop_force:acme-dev-1"} {
		c, err := r.Command(id)
		if err != nil {
			t.Fatal(err)
		}
		env := c.Environ()
		if len(env) == 0 || env[len(env)-1] != "FOMO_IDENTITY=agent-one" {
			t.Errorf("%s: does not end its environment with the project's identity", id)
		}
	}
	noIdentity := r
	noIdentity.BoxProject = "bolt"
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
