package landing

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// Claim 2: the ceiling comes only from origin's target branch, fetched just before the read: never the working tree, a
// commit the copy holds ahead of origin or a tag the copy is at; a value outside the floor and the ceiling is not
// taken; a fetch that fails (a concurrent one holds the ref) does not make the run refuse while the ref is readable.
func TestTheSpendCeilingComesOnlyFromTheFetchedTargetNeverTheWorkingTreeOrALocalCommit(t *testing.T) {
	r := newRig(t, nil)
	factory := filepath.Join(r.p.Main, "factory.toml")
	text, _ := os.ReadFile(factory)
	raised := func(ceiling string) string {
		return strings.Replace(string(text), "spend_ceiling = "+releaseCeil, "spend_ceiling = "+ceiling, 1)
	}
	take := func(value string) float64 {
		s, err := Load(r.p.Main)
		if err != nil {
			t.Fatal(err)
		}
		r.env.Settings = s
		got, err := r.env.NewSpend("main").Take(context.Background(), value)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	os.WriteFile(factory, []byte(raised("99")), 0o600) // edited by hand in the working tree, committed nowhere
	for value, want := range map[string]float64{"50": 0.67, "1.5": 1.5, "": 0.67, "0.05": 0.67, "abc": 0.67, "1e0": 0.67, "2.5": 0.67, "-1": 0.67, ".25": 0.25} {
		if got := take(value); got != want {
			t.Errorf("a working-tree ceiling of 99: %q gave %v, want %v", value, got, want)
		}
	}

	r.git("checkout", "-q", "--", "factory.toml")
	os.WriteFile(factory, []byte(raised("3.0")), 0o600) // a commit and a tag the copy is exactly at, pushed nowhere
	r.commit("a local commit")
	r.git("tag", "-a", "-m", "release", "v1")
	if got := take("2.5"); got != 0.67 {
		t.Errorf("a local commit and tag with a ceiling of 3: 2.5 gave %v, want origin's 2.0 to hold it to the default", got)
	}
	r.git("tag", "-d", "v1")
	r.git("reset", "-q", "--hard", "origin/main")

	other := filepath.Join(r.p.Root, "other") // someone else's push the copy has not fetched
	r.git("clone", "-q", r.p.Origin, other)
	gitfixture.Write(t, other, "factory.toml", raised("4.0"))
	gitfixture.Git(t, other, "commit", "-q", "-am", "an approved change")
	gitfixture.Git(t, other, "push", "-q", "origin", "main")
	if got := take("3.5"); got != 3.5 {
		t.Errorf("origin's ceiling is 4 after a push the copy had not fetched: 3.5 gave %v", got)
	}

	gitfixture.Write(t, other, "factory.toml", raised("1.0"))
	gitfixture.Git(t, other, "commit", "-q", "-am", "lowered")
	gitfixture.Git(t, other, "push", "-q", "origin", "main")
	realGit := r.env.Git
	holder := true // the daemon's own fetch of the same ref holds its lock and writes the ref meanwhile
	r.env.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if dir == r.env.Release && slices.Contains(args, "+refs/heads/main:refs/remotes/origin/main") {
			if holder {
				realGit(ctx, dir, args...)
				holder = false
			}
			return 128, "fatal: cannot lock ref 'refs/remotes/origin/main'"
		}
		return realGit(ctx, dir, args...)
	}
	if got := take("3.5"); got != 0.67 {
		t.Errorf("a fetch that fails over a lock whose holder wrote the ref (ceiling 1, held to the default 0.67): 3.5 gave %v", got)
	}

	gitfixture.Write(t, other, "factory.toml", raised("4.0"))
	gitfixture.Git(t, other, "commit", "-q", "-am", "raised again")
	gitfixture.Git(t, other, "push", "-q", "origin", "main")
	r.env.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if dir == r.env.Release && slices.Contains(args, "+refs/heads/main:refs/remotes/origin/main") { // a lock that never clears and a ref that never moves
			return 128, "fatal: cannot lock ref 'refs/remotes/origin/main'"
		}
		return realGit(ctx, dir, args...)
	}
	if got, err := r.env.NewSpend("main").Take(context.Background(), "3.5"); err == nil {
		t.Errorf("a persistent lock with an unmoved ref authorized %v", got)
	}

	r.env.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if dir == r.env.Release && slices.Contains(args, "+refs/heads/main:refs/remotes/origin/main") { // origin cannot be reached: the ref read is the older one
			return 128, "fatal: unable to access 'https://example.invalid/': Could not resolve host"
		}
		return realGit(ctx, dir, args...)
	}
	if got, err := r.env.NewSpend("main").Take(context.Background(), "3.5"); err == nil {
		t.Errorf("an unrefreshed ceiling authorized %v", got)
	}
	r.env.Git = realGit

	r.noApprovedRevision() // the approved revision cannot be read: no cap at all
	for _, value := range []string{"1.5", ""} {
		if got, err := r.env.NewSpend("main").Take(context.Background(), value); err == nil || !strings.HasPrefix(err.Error(), "No spend ceiling") {
			t.Errorf("an unreadable approved revision gave %v, %v for %q", got, err, value)
		}
	}
}

func TestOneRunSettingsServeOneRunAndARequestWithBadCommitsIsRefused(t *testing.T) {
	dir := t.TempDir()
	once := filepath.Join(dir, OnceName)
	os.WriteFile(once, []byte("A=1\n# note\nB = \"two\"\n"), 0o600)
	got, err := TakeOnce(dir)
	if err != nil || got["A"] != "1" || got["B"] != "two" {
		t.Fatalf("taken %v, %v", got, err)
	}
	if _, statErr := os.Stat(once); statErr == nil {
		t.Fatal("the file was kept")
	}
	os.WriteFile(once, []byte("not a setting\n"), 0o600) // a file written meanwhile, outside the subset
	if _, err := TakeOnce(dir); err == nil {
		t.Fatal("a file outside the subset was taken")
	}
	if got, err := TakeOnce(dir); err != nil || len(got) != 0 {
		t.Fatalf("the refused file was not deleted: %v %v", got, err)
	}

	good := `{"job":"j-1","try":1,"head":"` + strings.Repeat("a", 40) + `","base":"` + strings.Repeat("b", 40) + `","branch":"wip/x","pr":3,"plan":"x","target":"main","accept_flaky":true}`
	for text, ok := range map[string]bool{good: true,
		strings.Replace(good, strings.Repeat("a", 40), "abc", 1): false,
		strings.Replace(good, `"wip/x"`, `"--force"`, 1):         false,
		strings.Replace(good, `"j-1"`, `"../j"`, 1):              false,
		strings.Replace(good, `"main"`, `"ma in"`, 1):            false} {
		os.WriteFile(filepath.Join(dir, RequestName), []byte(text), 0o600)
		if r, found, err := ReadRequest(dir); (err == nil && found) != ok || (ok && !r.AcceptFlaky) {
			t.Errorf("%s: %v %v", text, found, err)
		}
	}
}

// Claim 5: a static-only retest needs a trusted success on the first parent, a clean merge and only prose since.
func TestAStaticOnlyRetestNeedsATrustedSuccessACleanMergeAndOnlyProseSince(t *testing.T) {
	r := newRig(t, nil)
	m0 := r.mainHead()
	parent := r.branch("feat", m0, map[string]string{"app/x.txt": "feature\n"})
	m1 := r.onMain(map[string]string{"docs/map/a.md": "prose\n"})
	m2 := r.onMain(map[string]string{"app/y.txt": "code\n"})
	mergeInto := func(name, base string, edit map[string]string) string {
		r.git("checkout", "-q", "-B", name, parent)
		r.git("merge", "-q", "--no-ff", "--no-commit", base)
		r.write(edit)
		r.git("add", "-A")
		r.git("commit", "-q", "-m", "merge main")
		r.git("push", "-q", "-f", "origin", name)
		head := r.git("rev-parse", "HEAD")
		r.git("checkout", "-q", "main")
		return head
	}
	clean, afterCode, evil := mergeInto("clean", m1, nil), mergeInto("late", m2, nil), mergeInto("evil", m1, map[string]string{"app/sneaky.txt": "x\n"})
	r.env.Run = func(ctx context.Context, c Command) Result {
		if c.Argv[0] != "prose-only" {
			return ExecRunner(ctx, c)
		}
		for _, path := range strings.Split(strings.TrimRight(c.Stdin, "\x00"), "\x00") {
			if !strings.HasSuffix(path, ".md") {
				return Result{Code: 1}
			}
		}
		return Result{}
	}
	var asked []string
	history := []githubapp.Status{owned("success", "Tests passed on "+m0)}
	r.env.Statuses = func(_ context.Context, sha string) ([]githubapp.Status, error) {
		asked = append(asked, sha)
		return history, nil
	}
	key := func(name, head, base string) string { return mustPrepare(t, r, r.request(name, head, base)).Scope.Key }

	if got := key("clean", clean, m1); got != StaticOnly || asked[0] != parent {
		t.Fatalf("a trusted success, a clean merge and prose since gave %q (asked %v)", got, asked)
	}
	history = []githubapp.Status{owned("success", "No checks needed on "+m0)}
	if got := key("clean", clean, m1); got != StaticOnly {
		t.Errorf("a no-checks success gave %q", got)
	}
	for name, rows := range map[string][]githubapp.Status{
		"another author's success":  {{State: "success", Context: StatusContext, Description: "Tests passed on " + m0, Creator: "someone-else"}},
		"a red parent":              {owned("failure", "Tests passed on "+m0)},
		"a red newest over a green": {owned("failure", "Tests failed"), owned("success", "Tests passed on "+m0)},
		"another context":           {{State: "success", Context: "other/check", Description: "Tests passed on " + m0, Creator: "the-bot[bot]"}},
		"no statuses":               nil,
	} {
		history = rows
		if got := key("clean", clean, m1); got == StaticOnly {
			t.Errorf("%s was trusted", name)
		}
	}
	history = []githubapp.Status{owned("success", "Tests passed on "+m0)}
	if got := key("late", afterCode, m2); got == StaticOnly {
		t.Error("code changed since the tested base and the retest was static only")
	}
	if got := key("evil", evil, m1); got == StaticOnly {
		t.Error("a merge with a change of its own was taken for a clean merge")
	}
}
