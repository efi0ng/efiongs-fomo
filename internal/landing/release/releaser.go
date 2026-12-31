package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
)

// RequestTag is the lightweight tag on GitHub that asks for the release made on request: it points at the commit to release.
const RequestTag = "release-request"

// Pusher pushes refs of a checkout's origin as the App: a *githubapp.Client.
type Pusher interface {
	PushRefs(ctx context.Context, checkout string, atomic bool, refs ...githubapp.RefPush) (string, error)
}

// Releaser makes a project's releases in the daemon's own clone, Work. A release is one chosen commit in, one tag
// out: the release commit (changelog section, change files deleted) is made on top of the chosen commit, so the tagged
// tree is that commit's code plus its own notes. It is merged into Target (a fast-forward, else a merge commit; it
// cannot conflict because only releases touch the changelogs, one at a time), and Target and the tag are pushed
// together, so GitHub has both or neither. Whatever fails leaves GitHub as it was and the change files where they
// were: the next release takes them.
type Releaser struct {
	Git    landing.Git
	Push   Pusher
	Work   string
	Target string
	Lines  []Line
	Now    func() time.Time
	// Ensure makes the clone when it is not there (a landing does); a request never does, the box's provisioning has.
	Ensure func(ctx context.Context, work string) error
	// Store keeps a note under key in the log store; Prefix is the project's place in it.
	Store  Putter
	Prefix string
	Say    func(string)
	// Name and Email are who the release commit, the tag and the merge are by: the landing bot's ([landing] bot_name and
	// bot_email). They are given to every git call that makes an object, so a release never depends on the identity of
	// the clone or of the machine; a Releaser without them makes no release.
	Name, Email string
	// Passes is where a line that needs a full pass looks for one; without it such a line releases nothing.
	Passes passes.Log
}

// notKnown is what a release could not learn, of GitHub, git or the log store: the request it serves stays.
type notKnown struct{ error }

// fullPass refuses the commit unless a full pass is on record for it.
func (r Releaser) fullPass(ctx context.Context, commit string) error {
	found, err := r.Passes.Find(ctx, commit)
	switch {
	case err != nil:
		return notKnown{fmt.Errorf("the log store could not be searched for a full pass: %v", err)}
	case !found:
		return fmt.Errorf("no full pass is on record for commit %s, so no tag was made. Ask for a full run of it with: landing request-full-run %s", commit, commit)
	}
	return nil
}

// documentationOnly refuses a release commit, checked out, that changes anything of the commit tested but the line's
// changelog and the change files the release deletes: the tag would ship what no run has seen.
func (r Releaser) documentationOnly(ctx context.Context, line Line, commit string, made *Made) error {
	changed, err := r.run(ctx, "diff", "--name-only", "--no-renames", "-z", commit, "HEAD")
	if err != nil {
		return err
	}
	for _, p := range strings.Split(changed, "\x00") {
		if p != "" && p != line.Changelog && !slices.Contains(made.Delete, p) {
			return fmt.Errorf("the release commit would change %s, which the full pass does not cover, so no tag was made", p)
		}
	}
	return nil
}

// maker is a git call that makes an object (a commit, an annotated tag, a merge): it carries the releaser's identity.
func (r Releaser) maker(ctx context.Context, args ...string) (int, string) {
	return r.Git(ctx, r.Work, append([]string{"-c", "user.name=" + r.Name, "-c", "user.email=" + r.Email}, args...)...)
}

func (r Releaser) make(ctx context.Context, args ...string) (string, error) {
	code, text := r.maker(ctx, args...)
	if code != 0 {
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args[:min(2, len(args))], " "), text)
	}
	return text, nil
}

func (r Releaser) run(ctx context.Context, args ...string) (string, error) {
	code, text := r.Git(ctx, r.Work, args...)
	if code != 0 {
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args[:min(2, len(args))], " "), text)
	}
	return text, nil
}

func (r Releaser) fetchTarget(ctx context.Context, tags bool) error {
	args := []string{"fetch", "-q", "origin", "+refs/heads/" + r.Target + ":refs/remotes/origin/" + r.Target}
	if tags {
		args = append(args, "--tags")
	}
	_, err := r.run(ctx, args...)
	return err
}

// remoteTags are GitHub's tags, from a listing of them.
func (r Releaser) remoteTags(ctx context.Context) ([]string, error) {
	text, err := r.run(ctx, "ls-remote", "--tags", "--refs", "origin")
	if err != nil {
		return nil, err
	}
	var names []string
	for ref := range refs(text) {
		names = append(names, strings.TrimPrefix(ref, "refs/tags/"))
	}
	return names, nil
}

// refs is {ref: commit} from `git ls-remote` output.
func refs(listing string) map[string]string {
	found := map[string]string{}
	for _, line := range strings.Split(listing, "\n") {
		if sha, ref, ok := strings.Cut(line, "\t"); ok && ref != "" {
			found[strings.TrimSpace(ref)] = sha
		}
	}
	return found
}

// waiting reads the change files of the checked-out commit, as the release reads them.
func (r Releaser) waiting(ctx context.Context, line Line) (map[string]string, error) {
	names, err := r.run(ctx, "ls-files", "--", line.Changes)
	if err != nil {
		return nil, err
	}
	texts := map[string]string{}
	for _, name := range strings.Split(names, "\n") {
		if name == "" || !line.IsChangeFile(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.Work, name))
		if err != nil {
			return nil, err
		}
		texts[name] = readText(data)
	}
	return texts, nil
}

// readText is a file read as Python's text mode read it: CRLF and CR end a line as LF does, so a checkout's line endings
// never change a release.
func readText(data []byte) string {
	r := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	return r.Replace(string(data))
}

// release makes the release of the line's change files waiting in commit, as the line's next tag; nil when none wait.
// The caller has fetched commit and GitHub's target.
func (r Releaser) release(ctx context.Context, line Line, commit string) (made *Made, err error) {
	for _, k := range []struct{ key, value string }{{"bot_name", r.Name}, {"bot_email", r.Email}} {
		if strings.TrimSpace(k.value) == "" {
			return nil, fmt.Errorf("no release can be made: [landing] %s is missing, and a release is by the landing bot", k.key)
		}
	}
	tags, err := r.remoteTags(ctx)
	if err != nil {
		return nil, notKnown{err}
	}
	tag := ""
	defer func() {
		if tag != "" { // GitHub has it after a push; a clone with a stray local tag would refuse to make it again
			r.Git(context.WithoutCancel(ctx), r.Work, "tag", "-d", tag)
		}
	}()
	if _, err := r.run(ctx, "checkout", "-q", "-f", "--detach", commit); err != nil {
		return nil, err
	}
	texts, err := r.waiting(ctx, line)
	if err != nil {
		return nil, err
	}
	changelog := filepath.Join(r.Work, line.Changelog)
	old, err := os.ReadFile(changelog)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	made, err = line.Make(tags, texts, readText(old), r.Now().Format("2006-01-02"))
	if err != nil || made == nil {
		return nil, err
	}
	if line.FullPass {
		if err := r.fullPass(ctx, commit); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(changelog, []byte(made.Changelog), 0o644); err != nil {
		return nil, err
	}
	for _, p := range made.Delete {
		if err := os.Remove(filepath.Join(r.Work, p)); err != nil {
			return nil, err
		}
	}
	if _, err := r.run(ctx, "add", "-A", "--", line.Changelog, line.Changes); err != nil { // the changelog, and the deletions
		return nil, err
	}
	if _, err := r.make(ctx, "commit", "-q", "-m", fmt.Sprintf("Release %s\n\nShips: %s.", made.Tag, strings.Join(made.Plans, ", "))); err != nil {
		return nil, err
	}
	if line.FullPass {
		if err := r.documentationOnly(ctx, line, commit, made); err != nil {
			return nil, err
		}
	}
	if _, err := r.make(ctx, "tag", "-a", made.Tag, "-m", made.TagMessage); err != nil {
		return nil, err
	}
	tag = made.Tag
	if _, err := r.run(ctx, "checkout", "-q", "-f", "--detach", "origin/"+r.Target); err != nil {
		return nil, err
	}
	if code, text := r.maker(ctx, "merge", "-q", "-m", "Merge "+tag, "refs/tags/"+tag+"^{commit}"); code != 0 {
		r.Git(ctx, r.Work, "merge", "--abort")
		return nil, fmt.Errorf("%s does not merge into %s: %s", tag, r.Target, text)
	}
	out, err := r.Push.PushRefs(ctx, r.Work, true,
		githubapp.RefPush{Src: "HEAD", Dst: "refs/heads/" + r.Target}, githubapp.RefPush{Src: "refs/tags/" + tag, Dst: "refs/tags/" + tag})
	if err != nil {
		if out == "" {
			out = err.Error()
		}
		return nil, fmt.Errorf("git push failed: %s", out)
	}
	return made, nil
}

// releasedIn is the newest tag of the line whose commit contains commit, "" when none does. GitHub's tags decide, never
// the log store's note, which agents can write: an earlier try released this and only a later step failed.
func (r Releaser) releasedIn(ctx context.Context, line Line, commit string, fetched bool) (string, error) {
	if !fetched {
		if _, err := r.run(ctx, "fetch", "-q", "origin", "+refs/tags/*:refs/tags/*"); err != nil {
			return "", err
		}
	}
	names, err := r.remoteTags(ctx)
	if err != nil {
		return "", err
	}
	pattern, newest := line.Pattern(), ""
	for _, tag := range names {
		if !pattern.MatchString(tag) {
			continue
		}
		if code, _ := r.Git(ctx, r.Work, "merge-base", "--is-ancestor", commit, "refs/tags/"+tag+"^{commit}"); code == 0 && (newest == "" || line.newer(tag, newest)) {
			newest = tag
		}
	}
	return newest, nil
}

// AfterLanding is what the daemon does right after a landing at commit (the merge on the target): for each line made
// at landing, a release when the landing brought in one of its change files. It returns the first tag it made or found
// ("" when no release was due) and the first error; it makes no release after an error. A change file left by an earlier
// failed release is taken by the next landing that brings one in, not by one that does not.
func (r Releaser) AfterLanding(ctx context.Context, commit string) (string, error) {
	var first string
	for _, line := range r.Lines {
		if line.When != AtLanding {
			continue
		}
		tag, err := r.afterLanding(ctx, line, commit)
		if err != nil {
			return first, err
		}
		if first == "" {
			first = tag
		}
	}
	return first, nil
}

func (r Releaser) afterLanding(ctx context.Context, line Line, commit string) (string, error) {
	if err := r.Ensure(ctx, r.Work); err != nil {
		return "", err
	}
	if err := r.fetchTarget(ctx, true); err != nil {
		return "", err
	}
	added, err := r.run(ctx, "diff", "--name-only", "--diff-filter=A", commit+"^1", commit)
	if err != nil {
		return "", err
	}
	brought := false
	for _, p := range strings.Split(added, "\n") {
		brought = brought || line.IsChangeFile(p)
	}
	if !brought {
		return "", nil
	}
	if tag, err := r.releasedIn(ctx, line, commit, true); err != nil || tag != "" {
		return tag, err
	}
	made, err := r.release(ctx, line, commit)
	if made == nil {
		return "", err
	}
	return made.Tag, err
}
