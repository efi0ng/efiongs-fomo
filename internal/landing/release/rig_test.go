package release

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// A rig is a local bare repository standing for GitHub, a seed clone that makes landings on it, and the daemon's own clone.
type rig struct {
	t      *testing.T
	origin string
	seed   string
	rel    *Releaser
	push   *pusher
	notes  *store
}

// pusher pushes as git does, to the clone's origin; a test makes it fail, or fail after the push reached GitHub, or
// have the target move on between the clone's fetch and the push.
type pusher struct {
	failBefore, failAfter bool
	before                func()
	calls                 [][]githubapp.RefPush
}

func (p *pusher) PushRefs(ctx context.Context, checkout string, atomic bool, refs ...githubapp.RefPush) (string, error) {
	p.calls = append(p.calls, refs)
	if p.before != nil {
		p.before()
	}
	if p.failBefore {
		return "refused", errors.New("git push: refused")
	}
	args := []string{"-C", checkout, "push", "-q"}
	if atomic {
		args = append(args, "--atomic")
	}
	args = append(args, "origin")
	for _, r := range refs {
		args = append(args, r.Src+":"+r.Dst)
	}
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		return string(out), errors.New("git push: " + string(out))
	}
	if p.failAfter {
		return "cut off", errors.New("git push: cut off")
	}
	return "", nil
}

// store records the notes and what GitHub held of the request tag when each was put.
type store struct {
	notes     map[string]string
	requestAt []string // the request tag's listing on GitHub at each put
	origin    string
	fail      bool
}

func (s *store) Put(ctx context.Context, key, text string) error {
	if s.fail {
		return errors.New("bucket refused")
	}
	out, _ := exec.Command("git", "-C", s.origin, "tag", "-l", RequestTag).Output()
	s.requestAt = append(s.requestAt, strings.TrimSpace(string(out)))
	s.notes[key] = text
	return nil
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var toolsLine = Line{Name: "tools", Prefix: "t-v", Changes: "chg", Changelog: "CHANGES.md", TouchedBy: "src/", When: AtLanding}
var shippedLine = Line{Name: "shipped", Prefix: "v", Changes: "ship", Changelog: "SHIPPED.md", TouchedBy: "app/", When: OnRequest}

func newRig(t *testing.T, lines ...Line) *rig {
	t.Helper()
	root := t.TempDir()
	r := &rig{t: t, origin: filepath.Join(root, "origin.git"), seed: filepath.Join(root, "seed"), push: &pusher{}}
	git(t, root, "init", "-q", "--bare", "-b", "main", r.origin)
	git(t, root, "clone", "-q", r.origin, r.seed)
	r.land(map[string]string{"src/a.txt": "a\n", "chg/README.md": "what a change file holds\n", "ship/README.md": "x\n"})
	work := filepath.Join(root, "work")
	git(t, root, "clone", "-q", r.origin, work)
	r.notes = &store{notes: map[string]string{}, origin: r.origin}
	r.rel = &Releaser{Git: landing.ExecGit, Push: r.push, Work: work, Target: "main", Lines: lines,
		Now: func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) }, Store: r.notes, Prefix: "proj",
		Ensure: func(context.Context, string) error { return nil }, Say: func(s string) { t.Log(s) },
		Name: "The Bot", Email: "bot@example.invalid"}
	return r
}

// land makes a commit on GitHub's main (a landing) and returns it.
func (r *rig) land(files map[string]string) string {
	r.t.Helper()
	if git(r.t, r.seed, "ls-remote", "--heads", "origin", "main") != "" {
		git(r.t, r.seed, "pull", "-q", "--rebase", "origin", "main")
	}
	write(r.t, r.seed, files)
	git(r.t, r.seed, "add", "-A")
	git(r.t, r.seed, "commit", "-q", "-m", "landing")
	git(r.t, r.seed, "push", "-q", "origin", "HEAD:main")
	return git(r.t, r.seed, "rev-parse", "HEAD")
}

func (r *rig) tags() string { return git(r.t, r.origin, "tag", "-l") }
func (r *rig) main() string { return git(r.t, r.origin, "rev-parse", "main") }
func (r *rig) show(rev, path string) string {
	out, err := exec.Command("git", "-C", r.origin, "show", rev+":"+path).CombinedOutput()
	if err != nil {
		return "<absent>"
	}
	return string(out)
}
func (r *rig) tagNamed(tag string) {
	r.t.Helper()
	git(r.t, r.seed, "tag", tag, "main")
	git(r.t, r.seed, "push", "-q", "origin", tag)
}
