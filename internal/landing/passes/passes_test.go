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
