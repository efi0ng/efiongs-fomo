package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

const (
	oldTag = "v0.20261201.0"
	midTag = "v0.20261210.0"
	newTag = "v0.20261220.2"
)

// rig is one updater run on fakes: a state folder, a running program, releases that a fake download serves, and a record of what was run.
type rig struct {
	t         *testing.T
	u         Update
	calls     []string // "<project> <tool args>"
	swapped   []string // the programs swapped to
	swapErr   error
	checkErr  error    // what the new Monitor says of this PC's settings
	checked   []string // the programs asked
	toolErr   map[string]error
	latest    string            // the suite the newest release names
	latestErr error             // the newest release cannot be read
	monitors  map[string]string // the Monitor source hash of each release
}

func release(suite, monitorHash string, program []byte) (manifest.Manifest, []byte) {
	sum := sha256.Sum256(program)
	file := manifest.File{Name: "monitor-linux-amd64", SHA256: hex.EncodeToString(sum[:])}
	return manifest.Manifest{Suite: suite, Tools: map[string]manifest.Tool{"monitor": {Version: "1.0.0", SourceSHA256: monitorHash,
		Files: map[string]manifest.File{"linux-amd64": file}}}}, program
}

func newRig(t *testing.T, running string, projects ...Project) *rig {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "running")
	if err := os.WriteFile(exe, []byte("running program"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, toolErr: map[string]error{}, latest: newTag, monitors: map[string]string{oldTag: "same", midTag: "same", newTag: "other"}}
	serve := func(url string) ([]byte, error) {
		if url == "https://example.test/latest/download/manifest.json" {
			if r.latestErr != nil {
				return nil, r.latestErr
			}
			m, _ := release(r.latest, r.monitors[r.latest], []byte("program of "+r.latest))
			return json.Marshal(m)
		}
		for suite, hash := range r.monitors {
			m, program := release(suite, hash, []byte("program of "+suite))
			switch url {
			case "https://example.test/download/" + suite + "/manifest.json":
				return json.Marshal(m)
			case "https://example.test/download/" + suite + "/monitor-linux-amd64":
				return program, nil
			}
		}
		return nil, errors.New("HTTP 404 for " + url)
	}
	r.u = Update{Projects: projects, Store: Store{Dir: dir, GOOS: "linux"}, State: dir, Running: running, Exe: exe, Cache: filepath.Join(dir, "cache"), Key: "linux-amd64",
		Source: launcher.Source{Releases: "https://example.test", Fetch: serve}, Say: func(string) {},
		Tool: func(p Project, args ...string) error {
			call := p.Name + " " + strings.Join(args, " ")
			r.calls = append(r.calls, call)
			return r.toolErr[call]
		},
		Swap:    func(exe string) error { r.swapped = append(r.swapped, exe); return r.swapErr },
		Check:   func(program string) error { r.checked = append(r.checked, program); return r.checkErr },
		Repoint: func(string) error { return nil }}
	return r
}

var (
	first   = Project{Name: "alpha", Checkout: "/a", Agents: true}
	agents  = Project{Name: "beta", Checkout: "/b", Agents: true}
	nothing = Project{Name: "gamma", Checkout: "/g"}
)

// Claims 2 and a project without an [agents] table: the parts run in order and a project without the table is left alone; a failed part does
// not stop the rest.
func TestThePartsRunInOrderAProjectWithoutAgentsIsLeftAloneAndAFailedPartStopsNothing(t *testing.T) {
	r := newRig(t, oldTag, nothing, first, agents)
	r.monitors[newTag] = "same" // nothing to swap: only the order is looked at
	r.u.BoxFolder = boxFolder(t, "")
	if err := r.u.Auto(); err != nil {
		t.Fatal(err)
	}
	want := "alpha fomo-agents install|beta fomo-agents install|the box file's folder ci-box dev-pod-settings"
	if got := strings.Join(r.calls, "|"); got != want {
		t.Errorf("ran %q, want %q (gamma has no [agents] table; the dev pod settings are written once, from the box file's folder)", got, want)
	}

	r = newRig(t, oldTag, first, agents) // no box file: no dev pod settings
	r.monitors[newTag] = "same"
	if err := r.u.Auto(); err != nil || strings.Contains(strings.Join(r.calls, "|"), "ci-box") {
		t.Errorf("with no box file: %v %v", err, r.calls)
	}

	r = newRig(t, oldTag, first, agents)
	r.u.BoxFolder = boxFolder(t, "")
	r.toolErr["alpha fomo-agents install"] = errors.New("exit status 1")
	err := r.u.Auto()
	if err == nil || !strings.Contains(err.Error(), "not placed in alpha") || len(r.calls) != 3 || len(r.swapped) != 1 {
		t.Errorf("a failed part: err %v, calls %v, swapped %v", err, r.calls, r.swapped)
	}
	if got := LoadState(r.u.State).Failure; !strings.Contains(got, "exit status 1") {
		t.Errorf("the reason is not kept for the lines: %q", got)
	}
}

// Claim: a release with the same Monitor does not restart the window; a different one downloads, checks and swaps, and the running
// program is kept for Go back.
func TestOnlyADifferentMonitorSwapsAndTheRunningOneIsKept(t *testing.T) {
	r := newRig(t, oldTag, agents)
	r.latest = midTag
	if err := r.u.Auto(); err != nil || len(r.swapped) != 0 {
		t.Fatalf("a release with the same Monitor: err %v, swapped %v", err, r.swapped)
	}
	r.latest = newTag
	if err := r.u.Auto(); err != nil || len(r.swapped) != 1 || r.swapped[0] != r.u.Store.File(newTag) {
		t.Fatalf("a different Monitor: err %v, swapped %v", err, r.swapped)
	}
	if got := r.u.Store.Tags(); strings.Join(got, " ") != oldTag+" "+newTag {
		t.Errorf("releases kept %v", got)
	}
	if _, err := os.Stat(r.u.Store.File(newTag)); err != nil {
		t.Error(err)
	}
}

// Claim: an up-to-date run re-ensures the way in at the running release, so a Mac whose outgoing build wrote the bundle gets the new one.
func TestAnUpToDateRunEnsuresTheWayInAtTheRunningRelease(t *testing.T) {
	r := newRig(t, oldTag, agents)
	r.latest = oldTag
	var pointed []string
	r.u.Repoint = func(exe string) error { pointed = append(pointed, exe); return nil }
	if err := os.MkdirAll(filepath.Dir(r.u.Store.File(oldTag)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.u.Store.File(oldTag), []byte("running program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.u.Auto(); err != nil || len(r.swapped) != 0 || len(pointed) != 1 || pointed[0] != r.u.Store.File(oldTag) {
		t.Errorf("err %v, swapped %v, pointed %v", err, r.swapped, pointed)
	}
}

// Claim: an entry that an older build made (the marker holds the exe, not its stamp) is made again once; one with exe and stamp is left.
func TestAnEntryOfAnOlderStampIsMadeAgain(t *testing.T) {
	dir := t.TempDir()
	path, marker, made := filepath.Join(dir, "entry"), filepath.Join(dir, "marker"), 0
	e := Entry{Stamp: "v2", Path: func() (string, bool) { return path, true },
		Make: func(path, exe string) error { made++; return os.WriteFile(path, []byte(exe), 0o644) }}
	if err := os.WriteFile(path, []byte("/opt/monitor"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("/opt/monitor"), 0o600); err != nil { // what the build before the stamp left
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		if changed, err := e.Ensure(marker, "/opt/monitor"); err != nil || changed != want || made != 1 {
			t.Fatalf("run %d: changed %v, err %v, made %d", i, changed, err, made)
		}
	}
	e.Stamp = ""
	if err := os.WriteFile(marker, []byte("/opt/monitor"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.Ensure(marker, "/opt/monitor"); err != nil || changed {
		t.Errorf("no stamp, marker is the exe: changed %v, err %v", changed, err)
	}
}

// Claim: a program whose sha256 is not the release's is never placed or run.
func TestADownloadWithAnotherSha256IsNeverPlaced(t *testing.T) {
	r := newRig(t, oldTag, agents)
	good := r.u.Source.Fetch
	r.u.Source.Fetch = func(url string) ([]byte, error) {
		if strings.HasSuffix(url, "/monitor-linux-amd64") {
			return []byte("tampered"), nil
		}
		return good(url)
	}
	if err := r.u.Auto(); err == nil || len(r.swapped) != 0 {
		t.Errorf("err %v, swapped %v", err, r.swapped)
	}
	if _, err := os.Stat(r.u.Store.File(newTag)); !os.IsNotExist(err) {
		t.Errorf("a program with the wrong sha256 was placed: %v", err)
	}
}

// Claim 3: an update that does not start ends with the reason kept, the release held back and Install offered; it is not tried again by
// itself.
func TestAnUpdateThatDoesNotStartIsHeldBackAndInstallStaysOffered(t *testing.T) {
	r := newRig(t, oldTag, agents)
	r.swapErr = errors.New("the new Monitor did not say its window was up within 60 seconds; the old Monitor was started again")
	if err := r.u.Auto(); err == nil {
		t.Fatal("no error")
	}
	state := LoadState(r.u.State)
	if !state.Holds(newTag) || !strings.Contains(state.Failure, "within 60 seconds") {
		t.Fatalf("state %+v", state)
	}
	r.swapErr = nil
	r.swapped = nil
	if err := r.u.Auto(); err != nil || len(r.swapped) != 0 {
		t.Errorf("tried again by itself: err %v, swapped %v", err, r.swapped)
	}
	view := View{Store: r.u.Store, State: r.u.State, Running: oldTag}
	if got := view.Factory(); got.Install != newTag || !strings.Contains(got.Failure, "within 60 seconds") {
		t.Errorf("Install %q, failure %q (the reason is kept with the hold while the last run went through without trying)", got.Install, got.Failure)
	}
	if err := r.u.Install(); err != nil || len(r.swapped) != 1 || LoadState(r.u.State).Holds(newTag) {
		t.Errorf("Install: err %v, swapped %v, state %+v", err, r.swapped, LoadState(r.u.State))
	}
}

// Claim 4: Go back starts the release before the running one (never a kept program its release does not name), and the release left is not installed again by itself.
func TestGoBackStartsTheReleaseBeforeAndTheOneLeftIsNotInstalledAgain(t *testing.T) {
	r := newRig(t, newTag, agents)
	for _, tag := range []string{oldTag, midTag} {
		if err := os.MkdirAll(filepath.Dir(r.u.Store.File(tag)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.u.Store.File(tag), []byte("program of "+tag), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(r.u.Store.File(midTag), []byte("changed since"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.u.Back(); err == nil || len(r.swapped) != 0 {
		t.Fatalf("went back to a program its release does not name: err %v, swapped %v", err, r.swapped)
	}
	if err := os.WriteFile(r.u.Store.File(midTag), []byte("program of "+midTag), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.u.Back(); err != nil || len(r.swapped) != 1 || r.swapped[0] != r.u.Store.File(midTag) {
		t.Fatalf("err %v, swapped %v", err, r.swapped)
	}
	if !LoadState(r.u.State).Holds(newTag) {
		t.Fatal("the release left is not held")
	}
	if len(r.checked) != 0 {
		t.Errorf("Go back ran a settings check: %v", r.checked)
	}
	r.u.Running, r.swapped = midTag, nil // the window that went back is now running, and the package still names the newest
	if err := r.u.Auto(); err != nil || len(r.swapped) != 0 {
		t.Errorf("installed again by itself: err %v, swapped %v", err, r.swapped)
	}
	r = newRig(t, oldTag, agents)
	if err := r.u.Back(); err == nil {
		t.Error("went back with no earlier release")
	}
}

func TestTheNewestThreeReleasesAreKept(t *testing.T) {
	s := Store{Dir: t.TempDir(), GOOS: "linux"}
	tags := []string{"v0.20261101.0", "v0.20261102.0", "v0.20261102.1", "v0.20261103.0", "v0.20261110.0"}
	for _, tag := range tags {
		_ = os.MkdirAll(filepath.Dir(s.File(tag)), 0o755)
		_ = os.WriteFile(s.File(tag), []byte("p"), 0o755)
	}
	s.Trim("v0.20261101.0") // the running one stays whatever its age
	if got := strings.Join(s.Tags(), " "); got != "v0.20261101.0 v0.20261102.1 v0.20261103.0 v0.20261110.0" {
		t.Errorf("kept %s", got)
	}
	if got := s.Previous("v0.20261103.0"); got != "v0.20261102.1" {
		t.Errorf("before 03 (a later number of a day sorts as a number): %s", got)
	}
}

// Claim 3 (the swap itself): no window up in time ends the new program and starts the old one again; a window that is up leaves the old one
// ended; a window that cannot be ended changes nothing.
func TestASwapThatDoesNotComeUpStartsTheOldProgramAgain(t *testing.T) {
	now := time.Unix(0, 0)
	var started, ended []string
	alive := true
	swap := Swap{State: t.TempDir(), Window: 7, OldExe: "old",
		Start: func(p string) (int, error) { started = append(started, p); return 100 + len(started), nil },
		End:   func(pid int) bool { ended = append(ended, string(rune('a'+pid%26))); return true },
		Alive: func(int) bool { return alive }, Now: func() time.Time { return now }, Sleep: func(d time.Duration) { now = now.Add(d) }}

	err := swap.To("new")
	if err == nil || !strings.Contains(err.Error(), "within 60 seconds") || !strings.Contains(err.Error(), "old Monitor was started again") ||
		strings.Join(started, " ") != "new old" || len(ended) != 2 {
		t.Fatalf("not up in time: %v; started %v; ended %v", err, started, ended)
	}

	started, ended = nil, nil
	alive = false
	if err := swap.To("new"); err == nil || !strings.Contains(err.Error(), "ended before its window was up") || strings.Join(started, " ") != "new old" {
		t.Errorf("a program that ends at once: %v, started %v", err, started)
	}

	started, ended, alive = nil, nil, true
	if err := os.WriteFile(readyPath(swap.State, 101), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := swap.To("new"); err != nil || strings.Join(started, " ") != "new" {
		t.Errorf("a window that is up: %v, started %v", err, started)
	}

	started = nil
	swap.End = func(int) bool { return false }
	if err := swap.To("new"); err == nil || len(started) != 0 {
		t.Errorf("a window that cannot be ended: %v, started %v", err, started)
	}
}

// Claim 5: a second install changes nothing: nothing is copied, no way in is made again and nothing starts again.
func TestASecondInstallChangesNothing(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "monitor-download")
	if err := os.WriteFile(exe, []byte("the program"), 0o755); err != nil {
		t.Fatal(err)
	}
	made, started := 0, 0
	entry := Entry{Path: func() (string, bool) { return filepath.Join(dir, "entry"), true },
		Make: func(path, exe string) error { made++; return os.WriteFile(path, []byte(exe), 0o644) }}
	in := Installer{Store: Store{Dir: filepath.Join(dir, "state"), GOOS: "linux"}, Entry: entry, Exe: exe, Tag: newTag,
		Start: func(string) error { started++; return nil }}
	first, err := in.Install()
	if err != nil || made != 1 || started != 1 || !strings.HasPrefix(first, "Installed") {
		t.Fatalf("first: %q %v, made %d, started %d", first, err, made, started)
	}
	if data, _ := os.ReadFile(in.Store.File(newTag)); string(data) != "the program" {
		t.Errorf("the placed program: %q", data)
	}
	second, err := in.Install()
	if err != nil || made != 1 || started != 1 || !strings.Contains(second, "already installed") {
		t.Errorf("second: %q %v, made %d, started %d", second, err, made, started)
	}
	in.Tag = "(devel)"
	if _, err := in.Install(); err == nil {
		t.Error("a program that is not a release was installed")
	}
}

// Claim 1 (the switch): a job runs only with the switch on and nothing running. (Brought over from the tooling's own switch test.)
func TestAJobRunsOnlyWithTheSwitchOnAndNothingRunning(t *testing.T) {
	on, busy, ran := false, "", 0
	gate := Gate{On: func() bool { return on }, Busy: func() string { return busy }}
	job := func() { ran++ }

	if gate.Run(job) || ran != 0 {
		t.Fatal("a job ran with the switch off")
	}
	if (Gate{}).Run(job) || ran != 0 {
		t.Fatal("a job ran with no switch at all")
	}
	on = true
	busy = "a merge run is going"
	if gate.Run(job) || ran != 0 {
		t.Fatal("a job ran during a merge run")
	}
	busy = ""
	if !gate.Run(job) || ran != 1 {
		t.Fatalf("with the switch on and nothing running the job ran %d times", ran)
	}
}

// Update and Go back say when the way in could not be pointed at the release now running.
func TestAWayInThatCannotBeRepointedIsSaid(t *testing.T) {
	r := newRig(t, newTag, agents)
	var said []string
	r.u.Say = func(line string) { said = append(said, line) }
	r.u.Repoint = func(string) error { return errors.New("no rights") }
	for _, tag := range []string{oldTag, midTag} {
		if err := os.MkdirAll(filepath.Dir(r.u.Store.File(tag)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.u.Store.File(tag), []byte("program of "+tag), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.u.Back(); err != nil || !strings.Contains(strings.Join(said, "\n"), "still starts the earlier Monitor: no rights") {
		t.Errorf("err %v, said %q", err, said)
	}
}

// Claim 2: a project's identity is in its own tool run's environment and nowhere else: the next project's run, and the Monitor's own
// environment, keep what they hold.
func TestAProjectsIdentityReachesOnlyItsOwnToolRun(t *testing.T) {
	t.Setenv(secretfile.IdentityKey, "monitor-own")
	named := Project{Name: "alpha", Checkout: "/a", Identity: "agent-one"}
	first := toolCommand(context.Background(), io.Discard, named, []string{"fomo-agents", "install"})
	second := toolCommand(context.Background(), io.Discard, agents, []string{"fomo-agents", "install"})
	if len(first.Env) == 0 || first.Env[len(first.Env)-1] != "FOMO_IDENTITY=agent-one" {
		t.Errorf("the project's own run does not end its environment with its identity")
	}
	if second.Env != nil {
		t.Errorf("a project with no identity got an environment of its own: %v", second.Env)
	}
	if got := os.Getenv(secretfile.IdentityKey); got != "monitor-own" {
		t.Errorf("the Monitor's own environment now holds %q", got)
	}
}

// Claims 1, 2, 3, 8 and decision 7: the Monitor follows the newest release whatever the projects are, never goes to an older one or to
// a "latest" that is not a release, stays on a failed reading, and says why on the "Last update" row.
func TestTheMonitorFollowsTheNewestReleaseAndNeverGoesDown(t *testing.T) {
	r := newRig(t, midTag) // no project at all
	if err := r.u.Auto(); err != nil || len(r.swapped) != 1 || r.swapped[0] != r.u.Store.File(newTag) {
		t.Fatalf("no [agents] project: err %v, swapped %v", err, r.swapped)
	}
	for name, c := range map[string]struct {
		latest, want string
		readErr      error
	}{
		"older":      {latest: oldTag, want: "is older than the running"},
		"not tag":    {latest: "main", want: "not a release"},
		"unreadable": {readErr: errors.New("offline"), want: "could not be read: "},
	} {
		r := newRig(t, midTag, agents)
		r.monitors["main"] = "other"
		r.latest, r.latestErr = c.latest, c.readErr
		err := r.u.Auto()
		if err == nil || !strings.Contains(err.Error(), c.want) || len(r.swapped) != 0 {
			t.Errorf("%s: err %v, swapped %v", name, err, r.swapped)
		}
		if got := LoadState(r.u.State).Failure; !strings.Contains(got, c.want) {
			t.Errorf("%s: the row's reason is %q", name, got)
		}
		if len(r.calls) != 1 {
			t.Errorf("%s: the project part did not run: %v", name, r.calls)
		}
	}
	r = newRig(t, midTag, agents) // equal: only the way in is ensured
	r.latest = midTag
	var pointed []string
	r.u.Repoint = func(exe string) error { pointed = append(pointed, exe); return nil }
	_ = os.MkdirAll(filepath.Dir(r.u.Store.File(midTag)), 0o755)
	_ = os.WriteFile(r.u.Store.File(midTag), []byte("p"), 0o755)
	if err := r.u.Auto(); err != nil || len(r.swapped) != 0 || len(pointed) != 1 {
		t.Errorf("equal release: err %v, swapped %v, pointed %v", err, r.swapped, pointed)
	}
}

// Claims 4, 5, 7 and decisions 4, 11, 12: the Monitor step runs first, every part runs after a failed one, a running Monitor that refuses
// monitor.toml or a factory.toml that cannot be read is named and stops nothing, and the run's failure names every part that failed.
func TestTheMonitorRunsFirstAndEveryPartRunsAfterAFailure(t *testing.T) {
	r := newRig(t, oldTag, first, agents)
	r.u.BoxFolder = boxFolder(t, "")
	r.u.Swap = func(exe string) error { r.calls = append(r.calls, "swap"); return nil }
	r.toolErr["alpha fomo-agents install"] = errors.New("one")
	r.toolErr["the box file's folder ci-box dev-pod-settings"] = errors.New("two")
	r.u.Earlier = []error{errors.New("project gamma is skipped: no factory.toml")}
	err := r.u.Auto()
	want := "swap|alpha fomo-agents install|beta fomo-agents install|the box file's folder ci-box dev-pod-settings"
	if got := strings.Join(r.calls, "|"); got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
	for _, s := range []string{"placed in alpha", "one", "dev pod settings were not written from the box file's folder", "two", "project gamma is skipped"} {
		if err == nil || !strings.Contains(err.Error(), s) {
			t.Errorf("the failure %v does not name %q", err, s)
		}
	}
	r = newRig(t, oldTag) // a refused monitor.toml leaves no projects, and the Monitor still moves
	r.u.Earlier = []error{errors.New("monitor.toml: unknown key")}
	if err := r.u.Auto(); err == nil || !strings.Contains(err.Error(), "unknown key") || len(r.swapped) != 1 {
		t.Errorf("refused settings: err %v, swapped %v", err, r.swapped)
	}
}

// Claim 8 and the Install button: Install moves to the newest release with no [agents] project, though it was held, and never to an older
// one or one that is not a release.
func TestInstallMovesToTheNewestReleaseAndNeverDown(t *testing.T) {
	r := newRig(t, oldTag)
	_ = LoadState(r.u.State).with(newTag, "").Save(r.u.State)
	if err := r.u.Install(); err != nil || len(r.swapped) != 1 || LoadState(r.u.State).Holds(newTag) {
		t.Fatalf("err %v, swapped %v", err, r.swapped)
	}
	for _, latest := range []string{oldTag, "main"} {
		r = newRig(t, midTag)
		r.monitors["main"] = "other"
		r.latest = latest
		if err := r.u.Install(); err == nil || len(r.swapped) != 0 {
			t.Errorf("latest %s: err %v, swapped %v", latest, err, r.swapped)
		}
	}
	view := View{Store: r.u.Store, State: r.u.State, Running: midTag}
	_ = LoadState(r.u.State).with(oldTag, "").Save(r.u.State)
	if got := view.Factory().Install; got != "" {
		t.Errorf("the button offers the older release %q", got)
	}
}

// A release whose Monitor refuses this PC's monitor.toml is not swapped in: held with its reason (shown on later looks, also for a release
// that failed to start), Install checks again and swaps once the check passes, and a newer release is tried by itself and clears the reason.
func TestAReleaseThatRefusesThePCsSettingsIsHeldWithItsReasonUntilInstallPassesOrANewerOneComes(t *testing.T) {
	const newer = "v0.20261221.0"
	r := newRig(t, oldTag, agents)
	r.monitors[newer] = "third"
	r.checkErr = errors.New("the new Monitor refuses this PC's monitor.toml: unknown key")
	if err := r.u.Auto(); err == nil || len(r.swapped) != 0 || len(r.checked) != 1 || r.checked[0] != filepath.Join(r.u.Cache, newTag, "monitor-linux-amd64") {
		t.Fatalf("a refused release: err %v, swapped %v, checked %v", err, r.swapped, r.checked)
	}
	if _, err := os.Stat(r.u.Store.File(newTag)); err == nil {
		t.Errorf("the refused program stayed placed: it would use a Go back slot and Go back could pick it")
	}
	view := View{Store: r.u.Store, State: r.u.State, Running: oldTag}
	for look := 0; look < 2; look++ { // the run that held it, then a run that does not try it again
		got := view.Factory()
		if got.Install != newTag || !strings.Contains(got.Failure, "unknown key") {
			t.Fatalf("look %d: Install %q, failure %q", look, got.Install, got.Failure)
		}
		if err := r.u.Auto(); err != nil || len(r.swapped) != 0 || len(r.checked) != 1 {
			t.Fatalf("tried again by itself: err %v, swapped %v, checked %v", err, r.swapped, r.checked)
		}
	}
	if err := r.u.Install(); err == nil || len(r.swapped) != 0 || !LoadState(r.u.State).Holds(newTag) {
		t.Errorf("Install with the file still refused: err %v, swapped %v", err, r.swapped)
	}
	r.checkErr = nil // the owner fixed monitor.toml
	if err := r.u.Install(); err != nil || len(r.swapped) != 1 || len(r.checked) != 3 || LoadState(r.u.State).Holds(newTag) {
		t.Errorf("Install after the fix: err %v, swapped %v, checked %v", err, r.swapped, r.checked)
	}
	if got := LoadState(r.u.State).Reasons[newTag]; got != "" {
		t.Errorf("the reason stayed after Install: %q", got)
	}

	r = newRig(t, oldTag, agents) // a newer release replaces the held one
	r.monitors[newer] = "third"
	r.checkErr = errors.New("refused")
	_ = r.u.Auto()
	r.checkErr, r.latest = nil, newer
	if err := r.u.Auto(); err != nil || len(r.swapped) != 1 || r.swapped[0] != r.u.Store.File(newer) {
		t.Fatalf("the newer release: err %v, swapped %v", err, r.swapped)
	}
	view = View{Store: r.u.Store, State: r.u.State, Running: newer}
	if got := view.Factory(); got.Install != "" || got.Failure != "" {
		t.Errorf("the old reason is still shown: %+v", got)
	}

	r = newRig(t, oldTag, agents) // passes the check, then does not start: held with its own reason
	r.swapErr = errors.New("the new Monitor ended before its window was up")
	_ = r.u.Auto()
	if s := LoadState(r.u.State); !s.Holds(newTag) || !strings.Contains(s.Reasons[newTag], "ended before") || len(r.checked) != 1 {
		t.Errorf("state %+v, checked %v", s, r.checked)
	}
}

// A held release's reason is shown with a project part's failure and through a failed reading of "latest" (Install stays offered), and a
// "latest" older than the running release is not shown as a newer Monitor.
func TestAHeldReasonStaysWithAProjectFailureAndAFailedLatestReading(t *testing.T) {
	r := newRig(t, oldTag, agents)
	r.checkErr = errors.New("unknown key")
	_ = r.u.Auto()
	r.checkErr = nil
	r.toolErr["beta fomo-agents install"] = errors.New("package failed")
	r.latest = newTag
	_ = r.u.Auto() // held: not tried again; the project part fails
	view := &View{Store: r.u.Store, State: r.u.State, Running: oldTag, Source: r.u.Source, Tags: func() ([]string, error) { return nil, nil }}
	view.Refresh()
	// A failed reading says nothing newer on the Monitor row, and a cold start (no reading ever made) still has the hold and its reason.
	cold := &View{Store: r.u.Store, State: r.u.State, Running: oldTag, Source: r.u.Source, Tags: func() ([]string, error) { return nil, nil }, Monitor: "v1.0.0"}
	r.latestErr = errors.New("offline")
	cold.Refresh()
	if got := cold.Factory(); got.Install != newTag || !strings.Contains(got.Failure, "unknown key") || got.Monitor.Newest != "" {
		t.Errorf("cold offline look: Install %q, failure %q, newest %q", got.Install, got.Failure, got.Monitor.Newest)
	}
	r.latestErr = nil
	for look, step := range []func(){func() {}, func() { r.latestErr = errors.New("offline"); view.Refresh() }} {
		step()
		got := view.Factory()
		if got.Install != newTag || !strings.Contains(got.Failure, "unknown key") || !strings.Contains(got.Failure, "package failed") {
			t.Errorf("look %d: Install %q, failure %q", look, got.Install, got.Failure)
		}
	}
	r.monitors["main"], r.latest = "other", "main" // a "latest" that is no release is not a newer Monitor either
	view.Refresh()
	if got := view.Factory().Monitor.Newest; got != "" {
		t.Errorf("a non-release latest is shown as newer: %q", got)
	}
	r.latestErr, r.latest = nil, oldTag
	older := &View{Store: r.u.Store, State: r.u.State, Running: midTag, Source: r.u.Source, Tags: func() ([]string, error) { return nil, nil }}
	older.Refresh()
	if got := older.Factory().Monitor.Newest; got != "" {
		t.Errorf("an older latest release is shown as newer: %q", got)
	}
}

// A running release whose manifest is gone (withdrawn) does not stop a newer release from coming in, and a day's number too large for an int
// still compares exactly, so Install never moves down.
func TestAWithdrawnRunningReleaseDoesNotBlockTheNewerOneAndHugeNumbersCompareExactly(t *testing.T) {
	r := newRig(t, "v0.20261205.0") // no manifest is served for it
	if err := r.u.Auto(); err != nil || len(r.swapped) != 1 || r.swapped[0] != r.u.Store.File(newTag) {
		t.Errorf("withdrawn running release: err %v, swapped %v", err, r.swapped)
	}
	const big, bigger = "v0.20261225.9223372036854775807", "v0.20261225.9223372036854775808"
	r = newRig(t, bigger)
	r.monitors[big], r.latest = "other", big
	if err := r.u.Install(); err == nil || len(r.swapped) != 0 {
		t.Errorf("Install moved down: err %v, swapped %v", err, r.swapped)
	}
}

// The check's own answer is the contract: a program that does not start is a refusal, and a new file is still read by a Monitor of before the plan.
func TestACheckThatDoesNotStartRefusesAndAnEarlierMonitorReadsTheNewStateFile(t *testing.T) {
	if err := (SettingsCheck{File: "x"}).Run(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a program that does not start passed the check")
	}
	dir := t.TempDir()
	if err := (State{Held: []string{newTag}, Failure: "f"}).with(oldTag, "why").Save(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(statePath(dir))
	var before struct { // the state of a release from before this plan
		Held    []string `json:"held"`
		Failure string   `json:"failure"`
	}
	if err := json.Unmarshal(data, &before); err != nil || len(before.Held) != 2 || before.Failure != "f" {
		t.Errorf("an earlier Monitor reads %+v (%v)", before, err)
	}
	if err := os.WriteFile(statePath(dir), []byte(`{"held":["`+newTag+`"],"failure":"f"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := LoadState(dir); !s.Holds(newTag) || s.Failure != "f" {
		t.Errorf("a state from before this plan: %+v", s)
	}
}

// Install when the newest release is the running one downloads and swaps nothing, and a refusing check never reaches (or deletes) the running
// release's kept program.
func TestInstallOfTheRunningReleaseTouchesNothing(t *testing.T) {
	r := newRig(t, newTag) // latest is newTag
	if _, err := r.u.Store.Place(newTag, r.u.Exe); err != nil {
		t.Fatal(err)
	}
	kept := r.u.Store.File(newTag)
	r.checkErr = errors.New("refused")
	if err := r.u.Install(); err != nil || len(r.swapped) != 0 || len(r.checked) != 0 {
		t.Errorf("err %v, swapped %v, checked %v", err, r.swapped, r.checked)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the running release's program is gone: %v", err)
	}
}

// A refused check never touches the kept releases: after Go back, the release it left (once the running one) is kept, and Install of it
// that the new Monitor's check refuses leaves its program where it was.
func TestARefusedRetryAfterGoBackKeepsThePreviouslyRunningProgram(t *testing.T) {
	r := newRig(t, newTag)
	for _, tag := range []string{midTag, newTag} {
		if err := os.MkdirAll(filepath.Dir(r.u.Store.File(tag)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.u.Store.File(tag), []byte("program of "+tag), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.u.Back(); err != nil {
		t.Fatal(err)
	}
	r.u.Running = midTag
	r.checkErr = errors.New("settings check timed out")
	if err := r.u.Install(); err == nil {
		t.Fatal("Install passed a refused check")
	}
	if got, err := os.ReadFile(r.u.Store.File(newTag)); err != nil || string(got) != "program of "+newTag {
		t.Errorf("the refused retry removed or changed the kept program: %q %v", got, err)
	}
	if len(r.checked) != 1 || r.checked[0] == r.u.Store.File(newTag) {
		t.Errorf("the check ran on %v: it must run on the download, before anything is placed", r.checked)
	}
}

// A running release's manifest that cannot be read for any reason but being gone leaves the Monitor as it is, and says so.
func TestAnUnreadableRunningManifestLeavesTheMonitorAsItIs(t *testing.T) {
	r := newRig(t, oldTag)
	fetch := r.u.Source.Fetch
	r.u.Source.Fetch = func(url string) ([]byte, error) {
		if strings.Contains(url, "/download/"+oldTag+"/manifest.json") {
			return nil, errors.New("connection reset")
		}
		return fetch(url)
	}
	err := r.u.Auto()
	if err == nil || !strings.Contains(err.Error(), "could not be read") || len(r.swapped) != 0 {
		t.Errorf("err %v, swapped %v", err, r.swapped)
	}
}

// A computer with no place for the Factory's programs still ends the run in the state: the Last update row names it and a refused monitor.toml.
func TestNoProgramCacheIsNamedOnTheLastUpdateRowWithTheSettingsRefusal(t *testing.T) {
	for _, name := range []string{"AFT_CACHE", "HOME", "XDG_CACHE_HOME", "USERPROFILE", "LOCALAPPDATA"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "monitor.toml")
	if err := os.WriteFile(file, []byte("unknown_key = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	code := Run([]string{"--state", dir, "--settings", file}, &out, settings.Env{}, "(devel)")
	got := LoadState(dir).Failure
	if code == 0 || !strings.Contains(got, "no place") || !strings.Contains(got, "unknown_key") {
		t.Errorf("exit %d; Last update %q", code, got)
	}
}

func TestTheHiddenUpdateWritesTheDevPodSettingsOnlyOnAComputerThatNamesABoxFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(name, dir)
	}
	checkout := filepath.ToSlash(t.TempDir())
	file := filepath.Join(dir, "monitor.toml")
	writeFile(t, filepath.Join(checkout, "factory.toml"), "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n")
	writeFile(t, file, "[[project]]\nname = \"a\"\nrepository = \"example-org/a\"\ncheckout = \""+checkout+"\"\nlanding = false\n")
	run := func() string {
		var out strings.Builder
		Run([]string{"--settings", file, "--state", t.TempDir()}, &out, settings.Env{Home: dir}, "")
		return out.String()
	}
	const writing = "Writing the dev pod settings"
	if got := run(); strings.Contains(got, writing) {
		t.Errorf("with no machine file:\n%s", got)
	}
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, machine, "box_file = '"+filepath.Join(dir, "box.toml")+"'\n")
	if got := run(); strings.Contains(got, writing) || strings.Count(got, "has no launcher") != 1 || strings.Contains(got, "dev pod settings were not") {
		t.Errorf("with a box file whose folder has no launcher:\n%s", got)
	}
	writeFile(t, filepath.Join(dir, launcher.BinDir, launcher.Name(runtime.GOOS)), "")
	if got := run(); strings.Count(got, writing) != 1 {
		t.Errorf("with a box file named:\n%s", got)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// boxFolder is a box file's folder that holds the launcher and this factory.toml.
func boxFolder(t *testing.T, factory string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, launcher.BinDir, launcher.Name(runtime.GOOS)), "")
	writeFile(t, filepath.Join(dir, "factory.toml"), factory)
	return dir
}

// The box file's folder keeps its tools current with no listed project, once when it is also listed; a part that fails there is named, a
// folder with no launcher is only a line in the update's log, and its commands run without the inherited identity and file pointers.
func TestTheUpdateKeepsTheBoxFilesFoldersToolsCurrent(t *testing.T) {
	const install, settingsCall = "the box file's folder fomo-agents install", "the box file's folder ci-box dev-pod-settings"
	agents, both := boxFolder(t, "[agents]\n"), install+"|"+settingsCall
	bare := t.TempDir()
	for name, c := range map[string]struct {
		folder  string
		listed  []Project
		fails   string
		calls   string
		failure string
	}{
		"no listed project":       {folder: agents, calls: both},
		"also a listed project":   {folder: agents, listed: []Project{{Name: "ops", Checkout: agents + string(filepath.Separator), Identity: "agent-one", Agents: true}, first}, calls: "alpha fomo-agents install|" + both},
		"no [agents] table":       {folder: boxFolder(t, ""), calls: settingsCall},
		"no launcher":             {folder: t.TempDir()},
		"no launcher, listed":     {folder: bare, listed: []Project{{Name: "ops", Checkout: bare, Agents: true}}},
		"the install fails":       {folder: agents, fails: install, calls: both, failure: "not placed in the box file's folder"},
		"the settings fail":       {folder: agents, fails: settingsCall, calls: both, failure: "not written from the box file's folder"},
		"unreadable factory.toml": {folder: boxFolder(t, "[agents"), calls: settingsCall, failure: "factory.toml cannot be read"},
	} {
		r := newRig(t, oldTag, c.listed...)
		r.monitors[newTag] = "same"
		r.u.BoxFolder = c.folder
		var said []string
		r.u.Say = func(line string) { said = append(said, line) }
		r.toolErr[c.fails] = errors.New("exit status 1")
		err := r.u.Auto()
		if got := strings.Join(r.calls, "|"); got != c.calls {
			t.Errorf("%s: ran %q, want %q", name, got, c.calls)
		}
		kept := LoadState(r.u.State).Failure
		if c.failure == "" && (err != nil || kept != "") || c.failure != "" && !strings.Contains(kept, c.failure) {
			t.Errorf("%s: err %v, Last update %q, want %q", name, err, kept, c.failure)
		}
		if got := strings.Count(strings.Join(said, "\n"), "has no launcher"); got != map[bool]int{true: 1}[strings.HasPrefix(name, "no launcher")] {
			t.Errorf("%s: the log says %q", name, said)
		}
	}
	t.Setenv(secretfile.IdentityKey, "monitor-own")
	t.Setenv(secretfile.SecretsPointer, "monitor-secrets")
	t.Setenv(secretfile.SettingsPointer, "monitor-settings")
	for _, args := range [][]string{{"fomo-agents", "install"}, {"ci-box", "dev-pod-settings"}} {
		env := toolCommand(context.Background(), io.Discard, Project{Checkout: agents, Box: true}, args).Env
		if env == nil || slices.ContainsFunc(env, func(e string) bool { return strings.Contains(e, "=monitor-") }) {
			t.Errorf("%v: a command of the box file's folder starts with the Monitor's identity or file pointers", args)
		}
	}
}
