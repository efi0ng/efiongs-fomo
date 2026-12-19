package release

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

var shipNote = "MINOR\nNew things.\n"

// ask puts the request tag on GitHub at commit, as `landing request-release` does.
func (r *rig) ask(commit string) {
	r.t.Helper()
	git(r.t, r.seed, "push", "-q", "origin", commit+":refs/tags/"+RequestTag)
}

func (r *rig) noteOf() map[string]string {
	r.t.Helper()
	text, ok := r.notes.notes["proj/releases/last-request.json"]
	if !ok {
		return nil
	}
	var note map[string]string
	if err := json.Unmarshal([]byte(text), &note); err != nil {
		r.t.Fatalf("note %q: %v", text, err)
	}
	return note
}

func TestARequestReleasesTheCommitItNamesWritesTheNoteBeforeTheTagGoesAndDeletesIt(t *testing.T) {
	r := newRig(t, toolsLine, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	r.land(map[string]string{"app/later.txt": "later\n", "ship/plan-y.md": patch})
	r.ask(chosen)
	line, released, err := r.rel.ServeRequest(context.Background())
	if err != nil || !released || line != "shipped release request: Released v1.0.0." {
		t.Fatalf("%q, %v, %v", line, released, err)
	}
	if got := r.tags(); got != "v1.0.0" {
		t.Errorf("tags %q: the request tag stays or no release", got)
	}
	if got := r.show("v1.0.0", "app/later.txt"); got != "<absent>" {
		t.Errorf("a later landing ships in the request's release")
	}
	if len(r.notes.requestAt) != 1 || r.notes.requestAt[0] != RequestTag {
		t.Errorf("the note must be put while the request tag is still on GitHub; listing at put: %q", r.notes.requestAt)
	}
	note := r.noteOf()
	if note["message"] != "Released v1.0.0." || note["tag"] != "v1.0.0" || note["request"] != chosen || note["at"] != "2026-12-19T10:00:00+00:00" {
		t.Errorf("note %v", note)
	}
}

func TestANoteAloneNeverSkipsARelease(t *testing.T) {
	r := newRig(t, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	r.notes.notes["proj/releases/last-request.json"] = `{"at":"x","message":"Released v1.0.0.","tag":"v1.0.0","request":"` + chosen + `"}`
	r.ask(chosen)
	if _, released, err := r.rel.ServeRequest(context.Background()); err != nil || !released || r.tags() != "v1.0.0" {
		t.Errorf("released %v, %v, tags %q", released, err, r.tags())
	}
}

func TestARequestAlreadyInsideATagIsDeletedWithoutAnotherReleaseOrANewNote(t *testing.T) {
	r := newRig(t, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	r.ask(chosen)
	if _, _, err := r.rel.ServeRequest(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.rel.Store = &store{notes: map[string]string{}, origin: r.origin} // an earlier try released it and only the deletion failed
	r.ask(chosen)
	line, released, err := r.rel.ServeRequest(context.Background())
	if err != nil || !released || line != "shipped release request: Released v1.0.0." || r.tags() != "v1.0.0" {
		t.Fatalf("%q, %v, %v, tags %q", line, released, err, r.tags())
	}
	if len(r.rel.Store.(*store).notes) != 0 {
		t.Errorf("a served request's note is left as it is")
	}
}

func TestARequestForACommitNotOnTheTargetOrWithNothingWaitingSaysSoAndIsDeleted(t *testing.T) {
	r := newRig(t, shippedLine)
	git(t, r.seed, "checkout", "-q", "-b", "side")
	write(t, r.seed, map[string]string{"app/side.txt": "s\n", "ship/plan-s.md": patch})
	git(t, r.seed, "add", "-A")
	git(t, r.seed, "commit", "-q", "-m", "side")
	git(t, r.seed, "push", "-q", "origin", "side")
	side := git(t, r.seed, "rev-parse", "HEAD")
	git(t, r.seed, "checkout", "-q", "-")
	for name, tc := range map[string]struct{ commit, want string }{
		"off the target":  {side, "The commit asked for is not on main, so nothing was released."},
		"nothing waiting": {r.main(), "No changes were waiting in the commit asked for, so nothing was released."},
	} {
		r.ask(tc.commit)
		line, released, err := r.rel.ServeRequest(context.Background())
		if err != nil || released || line != "shipped release request: "+tc.want || r.noteOf()["message"] != tc.want {
			t.Errorf("%s: %q, %v, %v, note %v", name, line, released, err, r.noteOf())
		}
		if listing := git(t, r.origin, "tag", "-l"); listing != "" {
			t.Errorf("%s: tags %q", name, listing)
		}
	}
}

func TestARequestThatCannotBeReadStaysOnGitHubForTheNextTry(t *testing.T) {
	r := newRig(t, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	r.ask(chosen)
	good := r.rel.Git
	r.rel.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if len(args) > 0 && args[0] == "fetch" {
			return 128, "network down"
		}
		return good(ctx, dir, args...)
	}
	if _, released, err := r.rel.ServeRequest(context.Background()); err == nil || released || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("%v, %v", released, err)
	}
	if got := git(t, r.origin, "tag", "-l", RequestTag); got != RequestTag || len(r.notes.notes) != 0 {
		t.Errorf("the request must stay and no note be written: %q, %v", got, r.notes.notes)
	}
	r.rel.Git = good
	if _, released, err := r.rel.ServeRequest(context.Background()); err != nil || !released {
		t.Errorf("the next try: %v, %v", released, err)
	}
}

func TestARequestThatCannotBeReleasedIsDeletedWithTheReasonRecorded(t *testing.T) {
	r := newRig(t, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	r.ask(chosen)
	r.push.failBefore = true
	// The deletion goes through the same pusher, so it is refused too: the error says so and the note is already there.
	if _, _, err := r.rel.ServeRequest(context.Background()); err == nil || !strings.Contains(err.Error(), "the request could not be deleted from GitHub: refused") {
		t.Fatalf("%v", err)
	}
	if got := r.noteOf()["message"]; got != "No shipped release was made: git push failed: refused" {
		t.Errorf("note %q", got)
	}
	r.push.failBefore = false
	if _, released, err := r.rel.ServeRequest(context.Background()); err != nil || !released {
		t.Errorf("after the refusal the request is still there and is served: %v, %v", released, err)
	}
}

func TestANoteThatCannotBeWrittenIsSaidAndTheReleaseStands(t *testing.T) {
	r := newRig(t, shippedLine)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote})
	var said []string
	r.rel.Say = func(s string) { said = append(said, s) }
	r.notes.fail = true
	r.ask(chosen)
	if line, released, err := r.rel.ServeRequest(context.Background()); err != nil || !released || line == "" {
		t.Fatalf("%q %v %v", line, released, err)
	}
	if len(said) != 1 || !strings.Contains(said[0], "bucket refused") || r.tags() != "v1.0.0" {
		t.Errorf("said %v, tags %q", said, r.tags())
	}
}

func TestNoRequestAndNoCloneSayNothingOrWhy(t *testing.T) {
	r := newRig(t, shippedLine)
	if line, released, err := r.rel.ServeRequest(context.Background()); line != "" || released || err != nil {
		t.Errorf("no request: %q %v %v", line, released, err)
	}
	r.rel.Work += "-missing"
	if _, _, err := r.rel.ServeRequest(context.Background()); err == nil || !strings.Contains(err.Error(), "is not made yet") {
		t.Errorf("no clone: %v", err)
	}
	if line, _, err := newRig(t, toolsLine).rel.ServeRequest(context.Background()); line != "" || err != nil {
		t.Errorf("no request line: %q %v", line, err)
	}
}

func TestRequestPushesTheTagOnTheTipOfTheTargetOnceAndSaysWhenItCannot(t *testing.T) {
	r := newRig(t, shippedLine)
	tip := r.land(map[string]string{"app/x.txt": "x\n"})
	git(t, r.seed, "remote", "set-url", "origin", r.origin)
	ctx := context.Background()
	ok, words := Request(ctx, landing.ExecGit, r.seed, "main", shippedLine, "")
	if !ok || words != "Shipped release requested for main at "+tip[:7]+". The runner takes it at its next free moment." {
		t.Fatalf("%v %q", ok, words)
	}
	if got := git(t, r.origin, "rev-parse", RequestTag+"^{commit}"); got != tip {
		t.Errorf("the tag is at %s, want %s", got, tip)
	}
	if ok, words = Request(ctx, landing.ExecGit, r.seed, "main", shippedLine, ""); ok || words != "A shipped release is already requested; the runner takes it at its next free moment." {
		t.Errorf("a second request: %v %q", ok, words)
	}
	git(t, r.origin, "tag", "-d", RequestTag)
	if ok, words = Request(ctx, landing.ExecGit, r.seed, "trunk", shippedLine, ""); ok || words != "GitHub has no trunk." {
		t.Errorf("no target: %v %q", ok, words)
	}
	failing := func(ctx context.Context, dir string, args ...string) (int, string) {
		if args[0] == "ls-remote" {
			return 128, "no route"
		}
		return landing.ExecGit(ctx, dir, args...)
	}
	if ok, words = Request(ctx, failing, r.seed, "main", shippedLine, ""); ok || words != "GitHub could not be read: no route" {
		t.Errorf("unreadable: %v %q", ok, words)
	}
}
