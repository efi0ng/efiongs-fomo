package passes

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

type store map[string]string

func (s store) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := s[key]
	return text, ok, nil
}

func (s store) Put(_ context.Context, key, text string) error {
	s[key] = text
	return nil
}

// A partial, failed, unread or flaky-accepted run is no pass, nor is one of another tree; a pass holds through changes
// the scope command called nothing to test, and through no other, whatever a later record says.
func TestOnlyAWholeCleanReadRunOfTheTreeIsAPassAndDocumentationKeepsIt(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"app.txt": "a\n"}, nil)
	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, work)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	// change is a branch of one commit on main, then merged into main as its pull request would be.
	change := func(name, file string) (req landing.Request, merged string) {
		req = landing.Request{Branch: name, Base: git("rev-parse", "main")}
		git("checkout", "-q", "-b", name)
		gitfixture.Write(t, p.Main, file, name+"\n")
		git("add", "-A")
		git("commit", "-q", "-m", name)
		req.Head = git("rev-parse", "HEAD")
		git("checkout", "-q", "main")
		git("merge", "-q", "--no-ff", "-m", "merge "+name, name)
		git("push", "-q", "origin", name, "main")
		return req, git("rev-parse", "HEAD")
	}
	req, commit := change("code", "app.txt")
	kept := store{}
	log := Log{Git: landing.ExecGit, Work: work, Target: "main", Store: kept, Prefix: "proj", Ensure: func(context.Context, string) error { return nil }}
	ctx := context.Background()
	record := func(tree string, changed map[string]any) []byte {
		r := map[string]any{"outcome": "tested", "exit_status": 0, "run_id": "r1", "scope": "full", "result_read": true,
			"flaky_accepted": []string{}, "tree": tree}
		maps.Copy(r, changed)
		data, _ := json.Marshal(r)
		return data
	}
	tree := func(commit string) string { return git("rev-parse", commit+"^{tree}") }
	found := func(commit string) bool {
		gitfixture.Git(t, work, "fetch", "-q", "origin")
		ok, err := log.Find(ctx, commit)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for name, changed := range map[string]map[string]any{
		"partial": {"scope": "tests-only"}, "static only": {"scope": "static-only"}, "failed": {"outcome": "suite_red", "exit_status": 10},
		"unread": {"result_read": false}, "flaky accepted": {"flaky_accepted": []string{"t::a"}}, "no flaky list": {"flaky_accepted": nil},
		"no tree": {"tree": nil}, "a tree that is no text": {"tree": 5}, "another tree": {"tree": tree(req.Base)},
	} {
		if err := log.Test(ctx, req, record(tree(commit), changed)); err != nil || len(kept) != 0 || found(commit) {
			t.Fatalf("%s is taken for a pass: %v %v", name, kept, err)
		}
	}
	if err := log.Test(ctx, req, record(tree(commit), nil)); err != nil || !found(commit) || found(req.Base) {
		t.Fatalf("a whole clean run: %v %v", kept, err)
	}
	docs, after := change("docs", "docs.md")
	if found(after) {
		t.Fatal("a change with no record keeps the pass")
	}
	cards := map[string]any{"scope": "none", "scope_note": landing.CardsOnly} // no scope command ran
	if err := log.Test(ctx, docs, record(tree(after), cards)); err != nil || found(after) {
		t.Fatalf("a shortcut keeps the pass: %v %v", kept, err)
	}
	if err := log.Test(ctx, docs, record(tree(after), map[string]any{"scope": "none"})); err != nil || !found(after) {
		t.Fatalf("a change with nothing to test: %v %v", kept, err)
	}
	again := docs // the same tree, merged into a commit that has no pass
	again.Base = git("rev-list", "--max-parents=0", "main")
	if err := log.Test(ctx, again, record(tree(after), map[string]any{"scope": "none"})); err != nil || !found(after) {
		t.Fatalf("a later record took the pass away: %v %v", kept, err)
	}
	// A marker on a base git does not have is no pass; a git that cannot answer of it is an error.
	docsKey, none := path.Join("proj", "passes", tree(after), "docs.json"), strings.Repeat("ab", 20)
	held := kept[docsKey]
	kept[docsKey] = `{"run_id":"r1","base":"` + none + `"}`
	if found(after) {
		t.Fatal("a marker that leads nowhere is a pass")
	}
	failing := log
	failing.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if strings.HasPrefix(args[len(args)-1], none) {
			return 128, "the object database cannot be read"
		}
		return landing.ExecGit(ctx, dir, args...)
	}
	if _, err := failing.Find(ctx, after); err == nil {
		t.Fatal("a git failure is taken for a commit git lacks")
	}
	kept[docsKey] = held
	code, later := change("more", "app.txt")
	if err := log.Test(ctx, code, record(tree(later), map[string]any{"scope": "tests-only"})); err != nil || found(later) {
		t.Fatalf("a change of code keeps the pass: %v %v", kept, err)
	}
}

// A full pass holds through a retest of the static checks alone only when the landing bot's newest result on the pull
// request leads to one, the pull request is unchanged, and the target was merged in cleanly. A second retest follows the first.
func TestAStaticOnlyRetestKeepsTheFullPassOfTheEarlierTestOnly(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"app.txt": "a\n", "docs.md": "d\n"}, nil)
	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, work)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	commit := func(branch, file, text string) string {
		git("checkout", "-q", branch)
		gitfixture.Write(t, p.Main, file, text)
		git("add", "-A")
		git("commit", "-q", "-m", text)
		git("push", "-q", "origin", branch)
		return git("rev-parse", "HEAD")
	}
	old := git("rev-parse", "main")
	git("branch", "feat")
	parent := commit("feat", "new.txt", "feature\n")
	base := commit("main", "docs.md", "newer\n")
	// update merges the target into a branch made at from, as the daemon's update does, with a change of its own or none.
	update := func(name, from, base, own string) landing.Request {
		git("checkout", "-q", "-B", name, from)
		git("merge", "-q", "--no-ff", "--no-commit", base)
		if own != "" {
			gitfixture.Write(t, p.Main, "own.txt", own)
			git("add", "-A")
		}
		git("commit", "-q", "-m", "update")
		git("push", "-q", "origin", name)
		return landing.Request{Branch: name, Head: git("rev-parse", "HEAD"), Base: base}
	}
	merged := func(base, head string) string {
		tree, _, _ := strings.Cut(git("merge-tree", "--write-tree", base, head), "\n")
		return tree
	}
	req, changed := update("clean", parent, base, ""), update("changed", parent, base, "own\n")
	pushed := landing.Request{Branch: "pushed", Base: base}
	git("branch", "pushed", "clean")
	pushed.Head = commit("pushed", "new.txt", "pushed after\n")

	success := func(base string) githubapp.Status {
		return githubapp.Status{Context: landing.StatusContext, Creator: "bot", State: "success", Description: landing.PassedText(base)}
	}
	ctx, full := context.Background(), map[string]string{path.Join("proj", "passes", merged(old, parent), "full.json"): `{"run_id":"r0"}`}
	retest := func(kept store, req landing.Request, statuses map[string][]githubapp.Status) Log {
		log := Log{Git: landing.ExecGit, Work: work, Target: "main", Store: kept, Prefix: "proj", Bot: "bot", Ensure: func(context.Context, string) error { return nil },
			Statuses: func(_ context.Context, sha string) ([]githubapp.Status, error) { return statuses[sha], nil }}
		record, _ := json.Marshal(map[string]any{"outcome": "tested", "exit_status": 0, "run_id": "r1", "scope": landing.StaticOnly, "result_read": true,
			"flaky_accepted": []string{}, "tree": merged(req.Base, req.Head)})
		if err := log.Test(ctx, req, record); err != nil {
			t.Fatal(err)
		}
		return log
	}
	byBot := map[string][]githubapp.Status{parent: {success(old)}, req.Head: {success(base)}}
	red, other, unrelated := success(old), success(old), success(parent)
	red.State, other.Creator = "failure", "someone"
	for name, c := range map[string]struct {
		passes   map[string]string
		req      landing.Request
		statuses map[string][]githubapp.Status
	}{
		"the earlier tree has no full pass":       {nil, req, byBot},
		"the earlier result is another's":         {full, req, map[string][]githubapp.Status{parent: {other}}},
		"the earlier result's newest is red":      {full, req, map[string][]githubapp.Status{parent: {red, success(old)}}},
		"the earlier base is not on the target":   {full, req, map[string][]githubapp.Status{parent: {unrelated}}},
		"the merge has a change of its own":       {full, changed, byBot},
		"the pull request changed after the test": {full, pushed, byBot},
	} {
		kept := store(maps.Clone(c.passes))
		if kept == nil {
			kept = store{}
		}
		if retest(kept, c.req, c.statuses); len(kept) != len(c.passes) {
			t.Errorf("%s: noted %v", name, kept)
		}
	}

	kept := store(maps.Clone(full))
	retest(kept, req, byBot)
	base2 := commit("main", "docs.md", "newest\n")
	again := update("again", req.Head, base2, "")
	log := retest(kept, again, byBot)
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "land", "again")
	git("push", "-q", "origin", "main")
	gitfixture.Git(t, work, "fetch", "-q", "origin")
	if found, err := log.Find(ctx, git("rev-parse", "main")); err != nil || !found || len(kept) != 3 {
		t.Errorf("the landed commit after two retests: %v, %v, %v", found, err, kept)
	}
	if found, err := log.Find(ctx, base2); err != nil || found {
		t.Errorf("a commit without the pull request: %v, %v", found, err)
	}
}
