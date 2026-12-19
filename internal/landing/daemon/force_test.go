package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// After a release of its own the loop asks for the update at once (forced): in the same pass when the slot is free,
// at the first pass with a free slot when a test occupies it.
func TestTheLoopForcesAnUpdateRightAfterItsOwnRelease(t *testing.T) {
	for name, occupied := range map[string]bool{"slot free": false, "slot occupied": true} {
		r := newRig(t)
		r.gh.merged = threeMerges()[:1]
		var forced []bool
		r.loop.Hooks.Update = func(_ context.Context, f bool) (bool, error) { forced = append(forced, f); return false, nil }
		request := filepath.Join(r.dir, landing.RequestName)
		if occupied {
			write(t, request, "{}")
		}
		_ = r.pass()
		if occupied {
			if len(forced) != 0 {
				t.Fatalf("%s: an update was asked for while a test occupied the slot: %v", name, forced)
			}
			if err := os.Remove(request); err != nil {
				t.Fatal(err)
			}
			_ = r.pass()
		}
		if len(forced) == 0 || !forced[len(forced)-1] {
			t.Errorf("%s: the update after the release was not forced: %v", name, forced)
		}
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
	siblings, err := SiblingsOf(a)
	if err != nil || len(siblings) != 2 {
		t.Fatalf("siblings %v, %v", siblings, err)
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
