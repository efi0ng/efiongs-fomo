package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// After it settles a merge, with or without a release, the loop asks for the update at once (forced): in the same pass
// when the slot is free, at the first pass with a free slot when a test occupies it. That is how the daemon's copy of the
// project follows the target with no poll of its own.
func TestTheLoopForcesAnUpdateRightAfterItSettlesAMerge(t *testing.T) {
	for name, c := range map[string]struct{ occupied, released bool }{
		"slot free": {false, true}, "slot occupied": {true, true}, "no release line": {false, false}, "no release line, slot occupied": {true, false}} {
		r := newRig(t)
		r.gh.merged = threeMerges()[:1]
		if !c.released {
			r.loop.Hooks.Release = nil
		}
		var forced []bool
		r.loop.Hooks.Update = func(_ context.Context, f bool) (bool, error) { forced = append(forced, f); return false, nil }
		request := filepath.Join(r.dir, landing.RequestName)
		if c.occupied {
			write(t, request, "{}")
		}
		_ = r.pass()
		if c.occupied {
			if len(forced) != 0 {
				t.Fatalf("%s: an update was asked for while a test occupied the slot: %v", name, forced)
			}
			if err := os.Remove(request); err != nil {
				t.Fatal(err)
			}
			_ = r.pass()
		}
		if len(forced) == 0 || !forced[len(forced)-1] {
			t.Errorf("%s: the update after the settled merge was not forced: %v", name, forced)
		}
	}
}

// The loop reads its project's facts and settings again at the start of each pass, so a copy the daemon moved is used at
// once; a read that fails keeps what the loop has, and says so once.
func TestTheLoopRereadsItsFactsAndSettingsAtEachPass(t *testing.T) {
	r := newRig(t)
	owner, bot := r.loop.Facts.Owner, r.loop.Facts.Markers.LandingBot
	moved := r.loop.Facts
	moved.Owner = "the-new-owner"
	var fail error
	r.loop.Reload = func() (queue.Facts, landing.Settings, error) {
		return moved, landing.Settings{BotLogin: "moved-bot"}, fail
	}
	r.mustPass()
	if r.loop.Facts.Owner != "the-new-owner" || r.loop.Facts.Markers.LandingBot != bot || r.loop.Settings.BotLogin != "moved-bot" {
		t.Fatalf("the moved facts %q and settings %q were not taken on the next pass (was %q)", r.loop.Facts.Owner, r.loop.Settings.BotLogin, owner)
	}
	fail = errors.New("factory.toml is half written")
	moved.Owner = "never-taken"
	r.mustPass()
	r.mustPass()
	if r.loop.Facts.Owner != "the-new-owner" || strings.Count(strings.Join(r.said, "\n"), "half written") != 1 {
		t.Fatalf("a failed reread changed the loop's facts to %q or said %v", r.loop.Facts.Owner, r.said)
	}
}

// A release line that fails after another made its tag leaves the landing released: the tag is on GitHub.
func TestATagMadeBeforeALaterLinesErrorStillCountsAsTheRelease(t *testing.T) {
	r := newRig(t)
	r.gh.merged = threeMerges()[:1]
	r.loop.Hooks.Release = func(context.Context, string) (*queue.ReleaseEntry, error) {
		return &queue.ReleaseEntry{Tag: "v1.1.0"}, errors.New("the second line was refused")
	}
	var forced bool
	r.loop.Hooks.Update = func(_ context.Context, f bool) (bool, error) { forced = forced || f; return false, nil }
	r.mustPass()
	if r.gh.count(3, "- Released as `v1.1.0`") != 1 || r.gh.count(3, "No release was made") != 0 || !forced {
		t.Fatalf("comments %+v, forced update %v", r.gh.comments[3], forced)
	}
	if !strings.Contains(strings.Join(r.said, "\n"), "after v1.1.0 was made: the second line was refused") {
		t.Fatalf("the error was not said: %v", r.said)
	}
	if r.exists(filepath.Join(SettlingName, sha('c')+".json")) {
		t.Fatal("a refusal was kept for a release that was made")
	}
}

// The update's check of one project refuses a file that lists a project twice, as the check of the whole file does.
func TestTheCheckOfOneProjectRefusesAFileThatListsAProjectTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.toml")
	write(t, path, "dir = \"/srv/d\"\n"+goodJobs+projectToml("acme/widgets", "w")+projectToml("acme/widgets", "w"))
	f, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	built := false
	build := func(context.Context, Host, Entry) (Wiring, error) {
		built = true
		return Wiring{}, errors.New("not reached")
	}
	var out strings.Builder
	code := Checker{Build: build, Out: &out, Only: "acme/widgets"}.Check(context.Background(), []File{f})
	if code != 1 || built || !strings.Contains(out.String(), "refused: project acme/widgets is listed twice") {
		t.Fatalf("exit %d, built %v, output %q", code, built, out.String())
	}
}

// A file's refusals reach across the daemon files of its folder: what it shares with another is refused, what two others
// share between themselves is not its business.
func TestAFilesRefusalsTouchOnlyWhatItSharesWithAnotherFileOfTheFolder(t *testing.T) {
	folder := t.TempDir()
	for name, body := range map[string]string{
		"a": "dir = \"/srv/a\"\n" + goodJobs + projectToml("acme/widgets", "w"),
		"b": "dir = \"/srv/b\"\n" + goodJobs + projectToml("acme/widgets", "w") + strings.Replace(projectToml("acme/gears", "x"), "/srv/x", "/srv/c", 4), // widgets twice, a folder shared with c
		"c": "dir = \"/srv/c\"\n" + goodJobs + projectToml("acme/gadgets", "g"),
	} {
		write(t, filepath.Join(folder, name+".toml"), body)
	}
	a, err := LoadFile(filepath.Join(folder, "a.toml"))
	if err != nil {
		t.Fatal(err)
	}
	siblings, skipped := SiblingsOf(a)
	if len(skipped) != 0 || len(siblings) != 2 {
		t.Fatalf("siblings %v, skipped %v", siblings, skipped)
	}
	got := strings.Join(RefusalsTouching(a, siblings), "\n")
	if !strings.Contains(got, "project acme/widgets is listed twice (in a and b)") || strings.Contains(got, filepath.Clean("/srv/c")) {
		t.Fatalf("refusals touching a: %q", got)
	}
	var out strings.Builder
	code := Checker{Build: func(context.Context, Host, Entry) (Wiring, error) { return Wiring{}, errors.New("not reached") }, Out: &out,
		Only: "acme/widgets", Siblings: siblings}.Check(context.Background(), []File{a})
	if code != 1 || !strings.Contains(out.String(), "refused: project acme/widgets is listed twice (in a and b)") {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
}

// A sibling file that does not load is named and left out: it stops neither the others nor this file's refusals.
func TestABrokenSiblingFileIsSkippedAndNamed(t *testing.T) {
	folder := t.TempDir()
	write(t, filepath.Join(folder, "a.toml"), "dir = \"/srv/a\"\n"+goodJobs+projectToml("acme/widgets", "w"))
	write(t, filepath.Join(folder, "b.toml"), "dir = \"/srv/b\"\n"+goodJobs+projectToml("acme/gadgets", "g"))
	write(t, filepath.Join(folder, "c.toml"), "dir = \"/srv/c\"\n[[project]\nhalf edited")
	a, err := LoadFile(filepath.Join(folder, "a.toml"))
	if err != nil {
		t.Fatal(err)
	}
	siblings, skipped := SiblingsOf(a)
	if len(siblings) != 1 || siblings[0].Name != "b" || len(skipped) != 1 || !strings.Contains(skipped[0], "c.toml") {
		t.Fatalf("siblings %v, skipped %v", siblings, skipped)
	}
}

// A branch update starts no job, so it keeps no guard through its calls to GitHub.
func TestABranchUpdateTakesNoGuardButATestDoes(t *testing.T) {
	r := newRig(t)
	pr := approved(7, head7)
	r.gh.open = []githubapp.Pull{pr}
	r.gh.behind = true
	r.gh.statuses[head7] = []githubapp.Status{{ID: 3, State: "success", Context: landing.StatusContext, Description: landing.PassedText(sha('0')), CreatedAt: t0.Add(-time.Hour), Creator: bot}}
	taken := 0
	r.loop.Hooks.Guard = func() (func(), bool) { taken++; return func() {}, false }
	r.loop.Hooks.Holding = func() bool { return false }
	r.mustPass()
	if len(r.gh.updates) != 1 || taken != 0 {
		t.Fatalf("branch updates %v, guards taken %d", r.gh.updates, taken)
	}
	r.loop.Hooks.Holding = func() bool { return true }
	r.gh.updates = nil
	r.mustPass()
	if len(r.gh.updates) != 0 {
		t.Fatalf("a branch was updated under a hold: %v", r.gh.updates)
	}
}
