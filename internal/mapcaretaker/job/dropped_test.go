package job_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker/job"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

const (
	appLogin  = "caretaker-app[bot]"
	droppedPR = 7
	body      = "The map caretaker checked the card below.\n\n## Cards\n\n- `docs/map/a.md`: reviewed in full; corrected (1 lines added, 1 removed)\n\n## Corrected\n\n- `docs/map/a.md`: \"old words\" - cmd/x.go\n"
)

func ownPull(first string) job.PullReader {
	return func(_ context.Context, repo, clientID, keyFile string, n int) (job.DroppedPull, error) {
		if repo != "acme/project" || n != droppedPR || clientID != clientID || keyFile == "" {
			return job.DroppedPull{}, errors.New("unexpected read")
		}
		return job.DroppedPull{Author: appLogin, App: appLogin, Branch: "map-caretaker/2026-12-20", Body: body, First: first}, nil
	}
}

func endsWithoutResult(r *rig) {
	r.review = func(_ *rig, _ []string, out func(string)) (int, error) { out("review: not run (test)"); return 3, nil }
}

func (r *rig) promptText() string {
	r.t.Helper()
	data, err := os.ReadFile(arg(r.argv, "--prompt"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// Claim: a run given a dropped caretaker pull request puts the card's diff and the pull request's findings into the first pass's prompt, before the card.
func TestADroppedPullRequestsDiffAndFindingsPrimeTheFirstPass(t *testing.T) {
	r := newRig(t)
	r.opts.Repo, r.opts.Dropped = "git@github.com:acme/project.git", droppedPR
	r.diffText = "-old words\n+new words"
	r.pull = ownPull(head)
	r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
		session(r, argv, result.Result{Ran: true}, nil)
		return 0, nil
	}
	r.run()
	prompt := r.promptText()
	for _, want := range []string{"pull request #7, dropped for a conflict", "-old words\n+new words", "\"old words\" - cmd/x.go", "## Cards\ndocs/map/a.md\n"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, "pull request #7") > strings.Index(prompt, "## Cards\ndocs/map/a.md") {
		t.Errorf("the primer comes after the card:\n%s", prompt)
	}
	if len(r.pullFetches) != 1 || strings.Join(r.pullFetches[0], " ") != "fetch -q --depth 2 origin refs/pull/7/head" {
		t.Errorf("the pull request's head was fetched as %v", r.pullFetches)
	}
}

// Claim: a number that cannot be read or fetched, or a pull request that is not the caretaker's for this card, gives a plain pass and a reason, never a refusal.
func TestAnUnusableDroppedPullRequestGivesAPlainPassAndAReason(t *testing.T) {
	cases := map[string]struct {
		change func(*rig)
		want   string
	}{
		"read fails": {func(r *rig) {
			r.pull = func(context.Context, string, string, string, int) (job.DroppedPull, error) {
				return job.DroppedPull{}, errors.New("404")
			}
		}, "could not be read: 404"},
		"fetch fails":    {func(r *rig) { r.pullFetchErr = errors.New("no such ref") }, "could not be fetched: no such ref"},
		"another author": {func(r *rig) { r.pull = foreign(func(p *job.DroppedPull) { p.Author = "someone" }) }, `opened by "someone"`},
		"another branch": {func(r *rig) { r.pull = foreign(func(p *job.DroppedPull) { p.Branch = "feature/x" }) }, "does not start with the caretaker's prefix"},
		"another card": {func(r *rig) {
			r.pull = foreign(func(p *job.DroppedPull) { p.Body = strings.ReplaceAll(body, "a.md", "b.md") })
		}, "does not name docs/map/a.md"},
		"no first commit": {func(r *rig) { r.pull = foreign(func(p *job.DroppedPull) { p.First = "" }) }, "first commit could not be told"},
	}
	for name, c := range cases {
		r := newRig(t)
		r.opts.Repo, r.opts.Dropped = "git@github.com:acme/project.git", droppedPR
		r.diffText, r.pull = "-x\n+y", ownPull(head)
		c.change(r)
		r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, result.Result{Ran: true}, nil)
			return 0, nil
		}
		a := r.run()
		said := strings.Join(r.said, "\n")
		if r.launched != 1 || a.Refused != "" || strings.Contains(r.promptText(), "dropped for a conflict") || !strings.Contains(said, "runs from scratch") || !strings.Contains(said, c.want) {
			t.Errorf("%s: launched %d, refused %q, said %q", name, r.launched, a.Refused, said)
		}
	}
}

func foreign(change func(*job.DroppedPull)) job.PullReader {
	return func(ctx context.Context, repo, id, key string, n int) (job.DroppedPull, error) {
		p, err := ownPull("abc")(ctx, repo, id, key, n)
		change(&p)
		return p, err
	}
}

// Claim: with a real repository, the first commit's diff is what primes the pass, and the clone stays at the new master: a settings file, a prompt or a
// card the dropped commit changed is never what the run reads or judges.
func TestTheCloneStaysAtTheNewMasterWhateverTheDroppedCommitChanged(t *testing.T) {
	remote, work := t.TempDir(), t.TempDir()
	run := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	r := newRig(t)
	put := func(files map[string]string) {
		for name, text := range files {
			file := filepath.Join(work, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(remote, "init", "-q", "--bare", "-b", "master")
	run(work, "init", "-q", "-b", "master")
	put(r.files)
	run(work, "add", "-A")
	run(work, "commit", "-q", "-m", "first")
	base := run(work, "rev-parse", "HEAD")
	// the dropped pull request: its first commit edits the card and tries to change the settings and the prompt
	run(work, "switch", "-q", "-c", "dropped")
	put(map[string]string{"docs/map/a.md": "# A\nthe dropped edit\n", "tools/audit.toml": strings.Replace(auditSettings, `["quality-profile.md"]`, `[]`, 1), "tools/map-prompt.md": "EVIL PROMPT\n\n## Cards\n"})
	run(work, "commit", "-q", "-am", "dropped")
	first := run(work, "rev-parse", "HEAD")
	run(work, "push", "-q", remote, first+":refs/pull/7/head")
	// the new master
	run(work, "switch", "-q", "master")
	put(map[string]string{"docs/map/a.md": "# A\nthe new master\n"})
	run(work, "commit", "-q", "-am", "master moves")
	master := run(work, "rev-parse", "HEAD")
	run(work, "push", "-q", remote, "master:refs/heads/master")
	if master == base {
		t.Fatal("master did not move")
	}

	r.opts.Repo, r.opts.Dropped = "git@github.com:acme/project.git", droppedPR
	r.pull = ownPull(first)
	r.realGit = func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		env = append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url."+remote+".insteadOf", "GIT_CONFIG_VALUE_0=git@github.com:acme/project.git")
		return job.ExecGit(ctx, dir, env, args...)
	}
	var cloneHead, cloneCard string
	r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
		clone := filepath.Join(r.dir, "map-caretaker", "clone")
		cloneHead = run(clone, "rev-parse", "HEAD")
		data, _ := os.ReadFile(filepath.Join(clone, "docs", "map", "a.md"))
		cloneCard = string(data)
		session(r, argv, result.Result{Ran: true}, nil)
		return 0, nil
	}
	a := r.run()
	prompt := r.promptText()
	if a.Refused != "" || !strings.Contains(prompt, "+the dropped edit") {
		t.Errorf("refused %q; the prompt lacks the dropped diff:\n%s", a.Refused, prompt)
	}
	if cloneHead != master || cloneCard != "# A\nthe new master\n" || strings.Contains(prompt, "EVIL") || !strings.HasPrefix(prompt, "Audit the card.") {
		t.Errorf("the clone is at %s (master %s), card %q, prompt:\n%s", cloneHead, master, cloneCard, prompt)
	}
	if strings.Contains(prompt, "protected = []") || strings.Contains(prompt, "tools/map-prompt.md") {
		t.Errorf("the diff carries more than the card:\n%s", prompt)
	}
}
