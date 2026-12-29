package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

func placed(t *testing.T, pkg string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".fomo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".fomo", "placed.json"), []byte(`{"package":"`+pkg+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func daemonOf(name string, checkouts ...string) daemon.File {
	f := daemon.File{Name: name}
	for i, c := range checkouts {
		f.Host.Projects = append(f.Host.Projects, daemon.Entry{Repo: "acme/p" + string(rune('1'+i)), Checkout: c})
	}
	return f
}

const twiceListed = "dir = \"/srv/d\"\n[jobs]\nrunner = \"/bin/job-runner\"\nconfig = \"/etc/jobs.toml\"\ncredentials = \"/etc/jobs.creds\"\n" +
	"[logstore]\nprogram = \"/p\"\nconfig = \"/c\"\n" +
	"\n[[project]]\nrepo = \"acme/widgets\"\ncheckout = \"/srv/w/release\"\ndir = \"/srv/w\"\nwork = \"/srv/w/work\"\njob_kind = \"w-test\"\nlog_prefix = \"w\"\nclient_id = \"Iv1.fake\"\nkey_file = \"/etc/w.pem\"\nbox = \"example-product\"\n"

// A daemon file with a mistake the check refuses is never run, and the update's check of one project refuses it too:
// two loops must not share a folder, a job kind or a place in the log store.
func TestDaemonRunAndTheUpdatesCheckRefuseWhatCheckRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.toml")
	if err := os.WriteFile(path, []byte(twiceListed+twiceListed[strings.Index(twiceListed, "\n[[project]]"):]), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"run", "--file", path, "--once"}, {"check", "--file", path, "--project", "acme/widgets"}} {
		var out, errs strings.Builder
		if code := runDaemon(args, &out, &errs, func(string) string { return "" }); code != 1 || !strings.Contains(out.String(), "refused: project acme/widgets is listed twice") {
			t.Errorf("%v: exit %d, output %q", args, code, out.String())
		}
	}
}

type fakeLines struct {
	tag string
	err error
}

func (f fakeLines) AfterLanding(context.Context, string) (string, error) { return f.tag, f.err }

// A tag a landing hook made comes back with the error of a later line, so the landing is recorded as released.
func TestTheLandingHookKeepsAMadeTagWithTheErrorOfALaterLine(t *testing.T) {
	failed := errors.New("the second line was refused")
	for name, c := range map[string]struct {
		in      fakeLines
		entry   string
		wantErr error
	}{
		"made":                {fakeLines{tag: "v1.1.0"}, "v1.1.0", nil},
		"made, then an error": {fakeLines{tag: "v1.1.0", err: failed}, "v1.1.0", failed},
		"none, an error":      {fakeLines{err: failed}, "", failed},
		"none due":            {fakeLines{}, "", nil},
	} {
		entry, err := landingHook(c.in)(context.Background(), "abc")
		if err != c.wantErr || (entry == nil) != (c.entry == "") || (entry != nil && entry.Tag != c.entry) {
			t.Errorf("%s: entry %+v, error %v", name, entry, err)
		}
	}
}

// `daemon run` reads the other daemon files of its file's folder and refuses what its file shares with one of them.
func TestDaemonRunRefusesWhatItsFileSharesWithAnotherFileOfTheFolder(t *testing.T) {
	folder := t.TempDir()
	one := strings.Replace(twiceListed, "dir = \"/srv/d\"", "dir = \"/srv/d1\"", 1)
	two := strings.Replace(strings.Replace(twiceListed, "dir = \"/srv/d\"", "dir = \"/srv/d2\"", 1), "acme/widgets", "acme/gears", 1)
	for name, body := range map[string]string{"one.toml": one, "two.toml": two} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errs strings.Builder
	code := runDaemon([]string{"run", "--file", filepath.Join(folder, "one.toml"), "--once"}, &out, &errs, func(string) string { return "" })
	if code != 1 || !strings.Contains(out.String(), "refused: folder") || !strings.Contains(out.String(), "is shared by one: acme/widgets and two: acme/gears") {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
}

// Every job the daemon itself starts (a project's test, a schedule, the review desk) is its own: the update waits for
// it with the projects held, never kept waiting by it.
func TestTheUpdaterCountsTheScheduleAndReviewKindsAsTheDaemonsOwn(t *testing.T) {
	file := daemonOf("a", placed(t, "v2.1.0"), placed(t, "v2.1.0"))
	file.Host.Update = &daemon.Update{Program: "/bin/landing", Setup: []string{"setup"}}
	file.Host.Projects[0].JobKind = "p1-test"
	file.Host.Projects[0].Schedule = []daemon.Schedule{{Name: "nightly", Kind: "p1-nightly"}, {Name: "weekly", Kind: "p1-weekly"}}
	file.Host.Projects[1].JobKind = "p2-test"
	file.Host.Reviews = &daemon.Reviews{Kind: "review"}
	up := newUpdater(file, nil, func(string) {})
	for _, want := range []string{"p1-test", "p2-test", "p1-nightly", "p1-weekly", "review"} {
		if !slices.Contains(up.Kinds, want) {
			t.Errorf("kinds %v lack %q", up.Kinds, want)
		}
	}
}

// A table with the old `release_tags` is refused by name; one without it builds with no note.
func TestReleaseTagsIsRefusedByName(t *testing.T) {
	daemonTable := "\n[daemon]\nowner = \"the-owner\"\naccept_label = \"accept-flaky\"\nresult_marker = \"acme-landing\"\n" +
		"review_marker = \"acme-review\"\nhead_result_marker = \"acme-head-result\"\nsession_bot = \"acme-dev[bot]\"\n"
	for name, c := range map[string]struct {
		extra string
		want  string
	}{
		"with it":    {"release_tags = \"v*\"\n", "unknown key landing.release_tags"},
		"without it": {"", ""},
	} {
		checkout := t.TempDir()
		keys := filepath.ToSlash(filepath.VolumeName(checkout)) + "/keys/"
		table := strings.Replace(strings.ReplaceAll(landingTOML, `"/keys/`, `"`+keys), "spend_key =", c.extra+"spend_key =", 1)
		text := "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n\n" + table + daemonTable
		if err := os.WriteFile(filepath.Join(checkout, "factory.toml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		e := daemon.Entry{Repo: "acme/widgets", Checkout: checkout, Dir: t.TempDir(), Work: t.TempDir(), JobKind: "w-test", LogPrefix: "w", Box: "example-product"}
		w, err := projectBuilder(nil, exampleBoxes(), time.Minute, nil)(context.Background(), daemon.Host{LogStore: &daemon.LogStore{}}, e)
		if c.want == "" { // only a daemon that updates itself asks a waiting test's box and looks for a release
			updating, uerr := projectBuilder(nil, exampleBoxes(), time.Minute, &selfupdate.Updater{})(context.Background(), daemon.Host{LogStore: &daemon.LogStore{}}, e)
			if uerr != nil || updating.Loop.Hooks.UpdateBox == nil || updating.Loop.Hooks.LookForRelease == nil || w.Loop.Hooks.UpdateBox != nil || w.Loop.Hooks.LookForRelease != nil {
				t.Errorf("the hooks of a daemon with and without an [update] table (%v)", uerr)
			}
		}
		if c.want == "" && (err != nil || len(w.Notes) > 0) || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: notes %q, error %v, want %q", name, w.Notes, err, c.want)
		}
	}
}

// Each product box is asked once as a daemon with an [update] table starts, also when another does not answer, and none is
// asked without one.
func TestOnlyADaemonThatUpdatesItselfAsksEachBoxOnceAtItsStart(t *testing.T) {
	var mu sync.Mutex
	dials := map[string]int{}
	boxes := map[string]*daemon.BoxJobs{}
	for _, name := range []string{"example-product", "other-product"} {
		boxes[name] = &daemon.BoxJobs{Box: name, Dial: func() (*nats.Conn, error) {
			mu.Lock()
			defer mu.Unlock()
			dials[name]++
			return nil, errors.New("down")
		}}
	}
	askBoxUpdates(nil, boxes, func(string) {})()
	if len(dials) != 0 {
		t.Errorf("a daemon with no [update] table asked %v", dials)
	}
	askBoxUpdates(&selfupdate.Updater{}, boxes, func(string) {})()
	if want := map[string]int{"example-product": 1, "other-product": 1}; !maps.Equal(dials, want) {
		t.Errorf("asked %v, want %v", dials, want)
	}
}

// exampleBoxes are the job services of the product box these tests' projects name; nothing connects to them.
func exampleBoxes() map[string]*daemon.BoxJobs {
	return map[string]*daemon.BoxJobs{"example-product": {Box: "example-product"}}
}
