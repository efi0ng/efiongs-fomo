package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
)

const patch = "PATCH\nFixed a thing.\n"

func TestALandingIsReleasedFromItsChangeFilesWithTheChangelogCommitAndTag(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "MINOR\nAdded b.\n"})
	tag, err := r.rel.AfterLanding(context.Background(), commit)
	if err != nil || tag != "t-v1.0.0" {
		t.Fatalf("tag %q, %v", tag, err)
	}
	wantLog := "## t-v1.0.0 — 2026-12-19\n\nShipped: plan-x.\n\nAdded b.\n\nRollback: none, the first release of this line.\n"
	if got := r.show("main", "CHANGES.md"); got != "\n\n"+wantLog { // the first section of an empty changelog, as the Python wrote it
		t.Errorf("changelog %q, want %q", got, wantLog)
	}
	if got := r.show("main", "chg/plan-x.md"); got != "<absent>" {
		t.Errorf("the change file stays: %q", got)
	}
	if got := git(t, r.origin, "cat-file", "-t", "t-v1.0.0"); got != "tag" {
		t.Errorf("the tag is %s, want an annotated one", got)
	}
	if got := git(t, r.origin, "tag", "-l", "--format=%(contents)", "t-v1.0.0"); got != "t-v1.0.0\n\nShips: plan-x.\nRollback target: none (first release of this line)." {
		t.Errorf("tag message %q", got)
	}
	if got := git(t, r.origin, "log", "-1", "--format=%s%n%n%b", "t-v1.0.0^{commit}"); got != "Release t-v1.0.0\n\nShips: plan-x." {
		t.Errorf("release commit %q", got)
	}
	if git(t, r.origin, "merge-base", "--is-ancestor", "t-v1.0.0^{commit}", "main"); r.main() != git(t, r.origin, "rev-parse", "t-v1.0.0^{commit}") {
		t.Errorf("main is not the release commit")
	}
	if got := git(t, r.rel.Work, "tag", "-l"); got != "" {
		t.Errorf("a local tag is left: %q", got)
	}
}

func TestAReleaseHoldsExactlyTheChosenCommitAlsoWhenTheTargetMovedOn(t *testing.T) {
	r := newRig(t, toolsLine)
	chosen := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "MINOR\nAdded b.\n"})
	r.land(map[string]string{"src/later.txt": "not chosen\n", "chg/plan-y.md": "PATCH\nLater.\n"})
	if _, err := r.rel.AfterLanding(context.Background(), chosen); err != nil {
		t.Fatal(err)
	}
	tag := "t-v1.0.0"
	if got := r.show(tag, "src/later.txt"); got != "<absent>" {
		t.Errorf("unchosen code ships in the tag: %q", got)
	}
	// What landed since is on the target, with the release, and its own change file waits for the next release.
	if r.show("main", "src/later.txt") == "<absent>" || r.show("main", "chg/plan-y.md") == "<absent>" || r.show("main", "src/b.txt") == "<absent>" {
		t.Errorf("main lost a landing")
	}
	if !strings.Contains(r.show("main", "CHANGES.md"), "Shipped: plan-x.") || strings.Contains(r.show("main", "CHANGES.md"), "plan-y") {
		t.Errorf("changelog %q", r.show("main", "CHANGES.md"))
	}
}

func TestACommitAlreadyInsideATagIsNotReleasedAgain(t *testing.T) {
	r := newRig(t, toolsLine)
	older := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "PATCH\nOlder.\n"})
	newer := r.land(map[string]string{"src/c.txt": "c\n", "chg/plan-y.md": "PATCH\nNewer.\n"})
	ctx := context.Background()
	first, err := r.rel.AfterLanding(ctx, newer)
	if err != nil || first != "t-v1.0.0" {
		t.Fatalf("%q, %v", first, err)
	}
	for _, commit := range []string{older, newer} { // the older merge is covered by the newer one's release
		if tag, err := r.rel.AfterLanding(ctx, commit); err != nil || tag != first {
			t.Errorf("a second pass gave %q, %v, want %q again", tag, err, first)
		}
	}
	if got := r.tags(); got != "t-v1.0.0" {
		t.Errorf("tags %q", got)
	}
}

func TestALandingWithNoChangeFileOrAProjectWithNoLinesMakesNoRelease(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n"})
	if tag, err := r.rel.AfterLanding(context.Background(), commit); tag != "" || err != nil || r.tags() != "" {
		t.Errorf("a landing with no change file: %q, %v, tags %q", tag, err, r.tags())
	}
	none := newRig(t)
	commit = none.land(map[string]string{"chg/plan-x.md": patch})
	if tag, err := none.rel.AfterLanding(context.Background(), commit); tag != "" || err != nil || none.tags() != "" || none.main() != commit {
		t.Errorf("no lines: %q, %v, tags %q", tag, err, none.tags())
	}
}

func TestTheNextVersionFollowsGitHubsNewestTagOfTheLineByNumberOnly(t *testing.T) {
	r := newRig(t, toolsLine)
	for _, tag := range []string{"t-v1.9.0", "t-v1.10.0", "v99.0.0", "t-v2.0.0-rc1"} { // another line's tag and a prerelease are not the line's
		r.tagNamed(tag)
	}
	git(t, r.rel.Work, "tag", "t-v7.0.0") // a tag only in the clone is not GitHub's
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": patch})
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err != nil || tag != "t-v1.10.1" {
		t.Fatalf("tag %q, %v, want t-v1.10.1", tag, err)
	}
}

func TestAFailedPushLeavesGitHubAndTheChangeFilesAsTheyWereAndTheNextTryReleases(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": patch})
	before := r.main()
	r.push.failBefore = true
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err == nil || !strings.Contains(err.Error(), "git push failed: refused") || tag != "" {
		t.Fatalf("%q, %v", tag, err)
	}
	if r.main() != before || r.tags() != "" || r.show("main", "chg/plan-x.md") == "<absent>" {
		t.Errorf("GitHub changed: main %s, tags %q", r.main(), r.tags())
	}
	if got := git(t, r.rel.Work, "tag", "-l"); got != "" {
		t.Errorf("a local tag is left: %q", got)
	}
	r.push.failBefore = false
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err != nil || tag != "t-v1.0.0" {
		t.Errorf("retry: %q, %v", tag, err)
	}
}

func TestACutOffPushThatReachedGitHubIsFoundAReleaseAndNotMadeAgain(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": patch})
	r.push.failAfter = true
	if _, err := r.rel.AfterLanding(context.Background(), commit); err == nil {
		t.Fatal("the cut-off push is an error")
	}
	r.push.failAfter = false
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err != nil || tag != "t-v1.0.0" || r.tags() != "t-v1.0.0" {
		t.Errorf("retry: %q, %v, tags %q", tag, err, r.tags())
	}
}

func TestTheTargetAndTheTagReachGitHubTogetherOrNotAtAll(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": patch})
	r.push.before = func() { r.land(map[string]string{"src/moved.txt": "the target moved on after the fetch\n"}) }
	if _, err := r.rel.AfterLanding(context.Background(), commit); err == nil {
		t.Fatal("a target that moved is refused")
	}
	if got := r.tags(); got != "" {
		t.Errorf("a tag reached GitHub with no release commit: %q", got)
	}
	r.push.before = nil
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err != nil || tag != "t-v1.0.0" {
		t.Errorf("retry: %q, %v", tag, err)
	}
}

func TestAChangeFileThatCannotBeReadRefusesTheReleaseNamingIt(t *testing.T) {
	r := newRig(t, toolsLine)
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "HUGE\nnotes\n"})
	before := r.main()
	if _, err := r.rel.AfterLanding(context.Background(), commit); err == nil || !strings.Contains(err.Error(), "chg/plan-x.md: the first line must be one of MAJOR, MINOR, PATCH, not 'HUGE'.") {
		t.Fatalf("%v", err)
	}
	if r.main() != before || r.tags() != "" {
		t.Errorf("GitHub changed")
	}
}

// Python read its files as text, so a checkout with CRLF line endings gave the same release as one with LF.
func TestAChangelogOrChangeFileWithCRLFLineEndingsReleasesAsIfItHadLF(t *testing.T) {
	r := newRig(t, toolsLine)
	git(t, r.seed, "config", "core.autocrlf", "false")
	git(t, r.rel.Work, "config", "core.autocrlf", "false")
	r.land(map[string]string{"CHANGES.md": "# Log\r\n\r\n## t-v0.9.0 — 2026-12-01\r\n\r\nOld.\r\n"})
	commit := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "MINOR\r\nAdded b.\r\nAnd more.\r\n"})
	if tag, err := r.rel.AfterLanding(context.Background(), commit); err != nil || tag != "t-v0.10.0" && tag != "t-v1.0.0" {
		t.Fatalf("tag %q, %v", tag, err)
	}
	if got := r.show("main", "CHANGES.md"); strings.Contains(got, "\r") {
		t.Errorf("the changelog keeps a carriage return: %q", got)
	}
}

// A release is by the identity the releaser is given, whatever the clone or the machine has: the commit, the tag and the
// merge carry it, and a releaser without one makes no release.
func TestAReleaseIsByTheIdentityItIsGivenNotTheCloneOrMachineOne(t *testing.T) {
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "x") // restored when the test ends
		os.Unsetenv(k)
	}
	r := newRig(t, toolsLine)
	chosen := r.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "MINOR\nAdded b.\n"})
	r.land(map[string]string{"src/later.txt": "later\n"}) // the target moves on, so the release is a merge
	r.rel.Name, r.rel.Email = "The Bot", "bot@example.invalid"
	if _, err := r.rel.AfterLanding(context.Background(), chosen); err != nil {
		t.Fatal(err)
	}
	want := "The Bot <bot@example.invalid>"
	for what, got := range map[string]string{
		"release commit": git(t, r.origin, "log", "-1", "--format=%an <%ae> / %cn <%ce>", "t-v1.0.0^{commit}"),
		"tag":            git(t, r.origin, "tag", "-l", "--format=%(taggername) <%(taggeremail:trim)>", "t-v1.0.0"),
		"merge":          git(t, r.origin, "log", "-1", "--format=%an <%ae> / %cn <%ce>", "main"),
	} {
		if !strings.Contains(got, want) || strings.Count(got, "The Bot") != strings.Count(got, "<") {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	bare := newRig(t, toolsLine)
	commit := bare.land(map[string]string{"src/b.txt": "b\n", "chg/plan-x.md": "MINOR\nAdded b.\n"})
	for _, who := range []struct{ name, email, missing string }{{"", "bot@example.invalid", "bot_name"}, {"The Bot", " ", "bot_email"}} {
		bare.rel.Name, bare.rel.Email = who.name, who.email
		if tag, err := bare.rel.AfterLanding(context.Background(), commit); err == nil || tag != "" || !strings.Contains(err.Error(), who.missing) {
			t.Errorf("without %s: tag %q, error %v", who.missing, tag, err)
		}
	}
	if bare.tags() != "" {
		t.Errorf("a release was made without an identity: %q", bare.tags())
	}
}

// A line that needs a full pass is made on request only and writes a .md changelog. It makes no tag without a pass on the
// very tree asked for, or with a release commit that changes more than documentation, and keeps the request when the log
// store cannot say. A line beside it without the setting releases as before.
func TestALineThatNeedsAFullPassReleasesOnlyATreeWithOne(t *testing.T) {
	line := shippedLine
	line.FullPass = true
	landingLine, app := line, line
	landingLine.When, app.Changelog = AtLanding, "app/config"
	for key, bad := range map[string]Line{"full_pass": landingLine, "changelog": app} {
		if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), ": "+key+" ") {
			t.Fatalf("%s: %v", key, err)
		}
	}

	r := newRig(t, toolsLine, line)
	chosen := r.land(map[string]string{"app/x.txt": "x\n", "ship/plan-x.md": shipNote, "src/b.txt": "b\n", "chg/plan-x.md": patch})
	log := &passStore{objects: map[string]string{}}
	r.rel.Passes = passes.Log{Git: landing.ExecGit, Work: r.rel.Work, Target: "main", Store: log, Ensure: r.rel.Ensure}
	ctx := context.Background()
	if tag, err := r.rel.AfterLanding(ctx, chosen); err != nil || tag != "t-v1.0.0" {
		t.Fatalf("the line without the setting: %q %v", tag, err)
	}

	log.err = errors.New("bucket refused")
	r.ask(chosen)
	if _, released, err := r.rel.ServeRequest(ctx); released || err == nil || !strings.Contains(err.Error(), "bucket refused; the request stays") || strings.Contains(err.Error(), "no full pass") {
		t.Fatalf("an unreadable store: %v %v", released, err)
	}
	if got := git(t, r.origin, "tag", "-l", RequestTag); got != RequestTag || r.noteOf() != nil {
		t.Fatalf("the request must stay: tags %q, note %v", got, r.noteOf())
	}
	real := r.rel.Git
	r.rel.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if args[0] == "merge-base" && args[len(args)-1] == "origin/main" {
			return 128, "bad object"
		}
		return real(ctx, dir, args...)
	}
	if _, released, err := r.rel.ServeRequest(ctx); released || err == nil || git(t, r.origin, "tag", "-l", RequestTag) == "" {
		t.Fatalf("git that cannot tell: %v %v", released, err)
	}
	for _, unanswered := range []string{"fetch", "ls-remote"} { // of the target, then of the tags the release counts from
		listed := 0
		r.rel.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
			if args[0] == unanswered && (unanswered == "fetch" && strings.Contains(args[len(args)-1], "refs/heads/") ||
				unanswered == "ls-remote" && args[1] == "--tags") {
				if listed++; unanswered == "fetch" || listed == 2 { // the first listing is releasedIn's
					return 128, "connection timed out"
				}
			}
			return real(ctx, dir, args...)
		}
		if _, released, err := r.rel.ServeRequest(ctx); released || err == nil || git(t, r.origin, "tag", "-l", RequestTag) == "" {
			t.Fatalf("GitHub that does not answer the %s: %v %v", unanswered, released, err)
		}
	}
	r.rel.Git, log.err = real, nil

	want := "shipped release request: No shipped release was made: no full pass is on record for commit " + chosen +
		", so no tag was made. Ask for a full run of it with: landing request-full-run " + chosen
	if line, released, err := r.rel.ServeRequest(ctx); err != nil || released || line != want || r.tags() != "t-v1.0.0" {
		t.Fatalf("no pass: %q %v %v, tags %q", line, released, err, r.tags())
	}

	record := fmt.Sprintf(`{"outcome":"verified","exit_status":0,"run_id":"r1","scope":"full","result_read":true,"flaky_accepted":[],"branch_head":%q,"tree":%q}`,
		chosen, git(t, r.seed, "rev-parse", chosen+"^{tree}"))
	if err := r.rel.Passes.Suite(ctx, []byte(record)); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(r.rel.Work, "ship", "stray.txt") // the release commit would take it up
	if err := os.WriteFile(stray, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.ask(chosen)
	if line, released, err := r.rel.ServeRequest(ctx); err != nil || released || !strings.Contains(line, "would change ship/stray.txt") || r.tags() != "t-v1.0.0" {
		t.Fatalf("more than documentation: %q %v %v", line, released, err)
	}
	r.ask(chosen)
	if _, released, err := r.rel.ServeRequest(ctx); err != nil || !released || r.tags() != "t-v1.0.0\nv1.0.0" {
		t.Fatalf("with a pass: %v %v, tags %q", released, err, r.tags())
	}
}

type passStore struct {
	objects map[string]string
	err     error
}

func (s *passStore) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := s.objects[key]
	return text, ok, s.err
}

func (s *passStore) Put(_ context.Context, key, text string) error {
	s.objects[key] = text
	return s.err
}
