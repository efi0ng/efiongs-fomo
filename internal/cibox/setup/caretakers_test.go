package setup_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// loadDaemonFile is the daemon's file the set-up wrote, as the daemon reads it and compares its places.
func loadDaemonFile(t *testing.T, w *world) daemon.Host {
	t.Helper()
	file := filepath.Join(t.TempDir(), "factory.toml")
	if err := os.WriteFile(file, []byte(w.host.Text("/etc/landing/daemons/factory.toml")), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := daemon.LoadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if refused := daemon.Refusals([]daemon.File{loaded}); len(refused) != 0 {
		t.Fatalf("the daemon would refuse its file: %v", refused)
	}
	return loaded.Host
}

// A product and two [[caretaker]] entries give three schedules, each entry's of its own period. The set-up makes an
// entry's copy and work clone over https with no key and runs nothing from them, and builds it no product box; the
// entry's job is given no deploy key.
func TestCaretakerEntriesAreSetUpBesideAProduct(t *testing.T) {
	w := centralWorld(t, boxtest.CentralEntriesText())
	w.started(t) // SWEEP_MAP_CARETAKER_DAYS=2, the products'
	root := &reads{Host: w.host}
	if err := setup.Run(w.box, root, w.fetch, w.nats, setup.Options{Caddy: w.caddy}); err != nil {
		t.Fatal(err, w.host.Said())
	}

	h := loadDaemonFile(t, w)
	if len(h.Projects) != 1 || len(h.Projects[0].Schedule) != 1 || h.Projects[0].Schedule[0].Days != 2 {
		t.Errorf("the product's schedules: %+v", h.Projects)
	}
	want := daemon.CaretakerEntry{Repo: "acme/tools", Checkout: "/srv/factory/caretakers/acme/tools/copy", Dir: "/srv/factory/caretakers/acme/tools/queue",
		Work: "/srv/factory/caretakers/acme/tools/work", LogPrefix: "caretakers/tools", ClientID: "id-1", KeyFile: "/srv/factory/github-app.pem",
		Kind: "repo-caretaker-tools", Days: 1}
	if len(h.Caretakers) != 2 || h.Caretakers[0] != want || h.Caretakers[1].Days != 7 || h.Caretakers[1].Kind != "repo-caretaker-skills" {
		t.Errorf("the daemon's caretakers: %+v", h.Caretakers)
	}

	jobsFile := filepath.Join(t.TempDir(), "job-runner.toml")
	if err := os.WriteFile(jobsFile, []byte(w.host.Text(jobConfig)), 0o600); err != nil {
		t.Fatal(err)
	}
	kinds, err := jobs.LoadConfig(jobsFile)
	if err != nil {
		t.Fatal(err)
	}
	argv := kinds.Kinds["repo-caretaker-tools"].Command
	if len(kinds.Kinds) != 4 || slices.Contains(argv, "--deploy-key-file") ||
		!strings.Contains(strings.Join(argv, " "), "--project /srv/factory/caretakers/acme/tools/copy --repo https://github.com/acme/tools.git --session caretaker.toml") {
		t.Errorf("the job service's kinds %v, an entry's command: %q", kinds.Kinds, argv)
	}

	clones := 0
	for _, command := range w.host.Commands() {
		if !strings.Contains(command, "/srv/factory/caretakers") {
			continue
		}
		switch {
		case strings.HasPrefix(command, "runuser -u factory -- ") && strings.Contains(command, " git clone "):
			clones++
			if strings.Contains(command, "sshCommand") || !strings.Contains(command, " https://github.com/acme/") || !strings.Contains(command, "core.symlinks=false") {
				t.Errorf("an entry's clone: %s", command)
			}
		case !strings.HasPrefix(command, "install -d ") && !strings.HasPrefix(command, "test -d "):
			t.Errorf("a command in an entry's folders: %s", command)
		}
	}
	if clones != 4 {
		t.Errorf("%d clones for two entries", clones)
	}
	if slices.ContainsFunc(root.paths, func(p string) bool { return strings.HasPrefix(p, "/srv/factory/caretakers/") }) {
		t.Errorf("root read an entry's file: %v", root.paths)
	}

	// 0 turns an entry off, and the products' period leaves the other entry's alone.
	w.box = centralWorld(t, strings.Replace(boxtest.CentralEntriesText(), "days = 7", "days = 0", 1)).box
	w.host.Files["/srv/factory/settings.env"].Data = []byte("SWEEP_MAP_CARETAKER_DAYS=0\n")
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err, w.host.Said())
	}
	if h := loadDaemonFile(t, w); len(h.Projects[0].Schedule) != 0 || h.Caretakers[0].Days != 1 || h.Caretakers[1].Days != 0 {
		t.Errorf("turned off: %+v %+v", h.Projects, h.Caretakers)
	}

	// Nothing but the set-up makes an entry's work clone, so one that is not made fails it.
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "no network", strings.HasSuffix(strings.Join(argv, " "), "/caretakers/acme/tools/work")
	}
	if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), "the work clone of acme/tools") {
		t.Errorf("an entry with no work clone: %v", err)
	}
}

// An entry's failing check is said by its repository and holds nothing back: an entry lands nothing, and the review desk,
// whose lines the same check gives, is not blamed for it.
func TestAnEntrysFailedCheckIsSaidAndNeverFailsTheSetUp(t *testing.T) {
	w := centralWorld(t, boxtest.CentralEntriesText())
	w.started(t)
	w.host.Answer = func(argv []string) (int, string, bool) {
		line := strings.Join(argv, " ")
		if !strings.Contains(line, "daemon check") || strings.Contains(line, "--project") {
			return 0, "", false
		}
		return 1, "acme/tools (daemon factory, the map caretaker only)\n  check failed: no App there\nreview desk (daemon factory): job kind review\n  acme/factory: marker x\n", true
	}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err, w.host.Said())
	}
	said := strings.Join(w.host.Said(), "\n")
	if !strings.Contains(said, "the map caretaker of acme/tools is not whole") || !strings.Contains(said, "no App there") ||
		strings.Contains(said, "review desk is not whole") || strings.Contains(said, "caretaker of acme/skills") {
		t.Errorf("said:\n%s", said)
	}
}
