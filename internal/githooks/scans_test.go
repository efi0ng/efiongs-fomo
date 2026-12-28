package githooks_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githooks"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

const (
	everyScan = "[hooks]\nprivate_terms = true\nnoreply_identity = true\n"
	good      = "1234+tester@users.noreply.github.com"
	zero      = "0000000000000000000000000000000000000000"
)

// scanned is a project whose identity passes and whose made-up denylist is set in the clone.
func scanned(t *testing.T, settings string) (project, string) {
	t.Helper()
	p := newProject(t, settings)
	t.Setenv("GIT_AUTHOR_EMAIL", good)
	t.Setenv("GIT_COMMITTER_EMAIL", good)
	list := filepath.Join(p.Root, "denylist.txt")
	gitfixture.Write(t, p.Root, "denylist.txt", "\ufeffzorblax\r\n# made-up terms\n\nquuxnard\n")
	gitfixture.Git(t, p.Main, "config", "aft.denylist", list)
	return p, list
}

// commit commits the files without any hook's say.
func commit(t *testing.T, dir, message string, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		gitfixture.Write(t, dir, name, text)
	}
	gitfixture.Git(t, dir, "add", "-A")
	gitfixture.Git(t, dir, "commit", "--allow-empty", "--no-verify", "-m", message)
	return gitfixture.Git(t, dir, "rev-parse", "HEAD")
}

// push runs pre-push for a push of the commit to a new branch.
func (p project) push(dir, id string) (int, string) {
	p.t.Helper()
	return p.hook(dir, "pre-push", "refs/heads/x "+id+" refs/heads/x "+zero+"\n", launcher.Source{})
}

// says checks a refusal or a pass, what it must say, and that no secret is in it.
func says(t *testing.T, code, want int, out string, texts ...string) {
	t.Helper()
	if code != want {
		t.Errorf("status %d, want %d\n%s", code, want, out)
	}
	for _, text := range texts {
		if !strings.Contains(out, text) {
			t.Errorf("no %q in:\n%s", text, out)
		}
	}
	if strings.Contains(out, fakeSecret()) {
		t.Errorf("the output holds the secret:\n%s", out)
	}
}

// The trials of the shell hooks these scans replace, each with the same outcome, through real git and the placed hooks.
func TestTheHooksRefuseAndPassWhatTheShellHooksDid(t *testing.T) {
	p, list := scanned(t, everyScan)
	if err := githooks.On(p.Main, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	comments := filepath.Join(p.Root, "comments.txt")
	gitfixture.Write(t, p.Root, "comments.txt", "# only a comment\n\n")
	gitfixture.Write(t, p.Root, "msg.txt", "add clean\n\n# zorblax only in a comment line\n")
	missing := filepath.Join(p.Root, "nonexistent.txt")
	stage := func(file, content string) {
		gitfixture.Git(t, p.Main, "reset", "-q", "--hard")
		gitfixture.Git(t, p.Main, "clean", "-fdqx", "-e", ".fomo-bin")
		gitfixture.Write(t, p.Main, file, content+"\n")
		gitfixture.Git(t, p.Main, "add", file)
	}
	for _, c := range []struct {
		name, file, content, config, env, message, says string
		passes                                          bool
	}{
		{name: "planted fake secret", file: "secret.txt", content: `token = "` + fakeSecret() + `"`, says: "gitleaks found a secret"},
		{name: "word in a file", file: "notes.txt", content: "this mentions ZorBlax in a file", says: "staged file 'notes.txt' contains denylist term 'zorblax'"},
		{name: "word only in a file name", file: "zorblax.txt", says: "file name 'zorblax.txt' contains denylist term 'zorblax'"},
		{name: "word in the message", message: "mention quuxnard here", says: "commit message contains denylist term 'quuxnard'"},
		{name: "author email", env: "GIT_AUTHOR_EMAIL=someone@example.com", says: "author email is not a users.noreply.github.com address"},
		{name: "committer email", env: "GIT_COMMITTER_EMAIL=someone@example.com", says: "committer email is not a users.noreply.github.com address"},
		{name: "word in the author address", env: "GIT_AUTHOR_EMAIL=1+zorblax@users.noreply.github.com", says: "author identity contains denylist term 'zorblax'"},
		{name: "word in the committer address", env: "GIT_COMMITTER_EMAIL=1+zorblax@users.noreply.github.com", says: "committer identity contains denylist term 'zorblax'"},
		{name: "path unset", config: "-", says: "no denylist: set"},
		{name: "path missing", config: missing, says: "denylist file is missing or unreadable"},
		{name: "comment-only list", config: comments, says: "denylist has no terms"},
		{name: "AFT_DENYLIST, term in a file", config: "-", env: "AFT_DENYLIST=" + list, file: "notes.txt", content: "this mentions zorblax in a file", says: "staged file 'notes.txt' contains denylist term 'zorblax'"},
		{name: "AFT_DENYLIST, missing file", config: "-", env: "AFT_DENYLIST=" + missing, says: "denylist file is missing or unreadable"},
		{name: "word only in a message comment", message: "-F", passes: true},
		{name: "clean commit", file: "clean2.txt", passes: true},
	} {
		switch c.config {
		case "":
			gitfixture.Git(t, p.Main, "config", "aft.denylist", list)
		case "-":
			_ = command.New("git", "-C", p.Main, "config", "--unset-all", "aft.denylist").Run() // exit 5 when it is unset already
		default:
			gitfixture.Git(t, p.Main, "config", "aft.denylist", c.config)
		}
		if c.file == "" {
			c.file = "clean.txt"
		}
		if c.content == "" {
			c.content = "harmless " + c.name
		}
		stage(c.file, c.content)
		args := []string{"-C", p.Main, "commit", "-qm", "add " + c.file}
		switch c.message {
		case "":
		case "-F":
			args = []string{"-C", p.Main, "commit", "-q", "-F", filepath.Join(p.Root, "msg.txt")}
		default:
			args[len(args)-1] = c.message
		}
		cmd := command.New("git", args...)
		if c.env != "" {
			cmd.Env = append(os.Environ(), c.env)
		}
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.passes || !strings.Contains(string(out), c.says) || strings.Contains(string(out), fakeSecret()) {
			t.Errorf("%s: passed %v\n%s", c.name, err == nil, out)
		}
		t.Logf("%s: passed %v: %s", c.name, err == nil, strings.TrimSpace(string(out)))
	}
}

// Commits made with no hook are stopped by the push, and the remote gets nothing.
func TestAPushRefusesASecretAndATermCommittedWithoutHooks(t *testing.T) {
	p, _ := scanned(t, everyScan)
	commit(t, p.Main, "add keys", map[string]string{"keys.txt": "token = " + fakeSecret() + "\n"})
	commit(t, p.Main, "add notes", map[string]string{"notes.txt": "the line about zorblax\n"})
	if err := githooks.On(p.Main, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	before := gitfixture.Git(t, p.Origin, "rev-parse", "main")
	out, err := command.New("git", "-C", p.Main, "push", "origin", "main").CombinedOutput()
	if err == nil || gitfixture.Git(t, p.Origin, "rev-parse", "main") != before {
		t.Fatalf("the push went through\n%s", out)
	}
	says(t, 1, 1, string(out), "pre-push: gitleaks: github-pat in 'keys.txt' (commit ", "pre-push: refused: gitleaks found a secret",
		"file 'notes.txt' contains denylist term 'zorblax'")
	if strings.Contains(string(out), "the line about") {
		t.Errorf("the output holds the matching line:\n%s", out)
	}
	t.Log(string(out))
}

// What only a merge holds is read: a resolution of two, and what a merge of three adds.
func TestAPushReadsWhatAMergeAdds(t *testing.T) {
	p, _ := scanned(t, everyScan)
	gitfixture.Git(t, p.Main, "checkout", "-qb", "other")
	commit(t, p.Main, "other", map[string]string{"f.txt": "other\n"})
	gitfixture.Git(t, p.Main, "checkout", "-qb", "third", "main")
	commit(t, p.Main, "third", map[string]string{"g.txt": "third\n"})
	gitfixture.Git(t, p.Main, "checkout", "-q", "main")
	ours := commit(t, p.Main, "ours", map[string]string{"f.txt": "ours\n"})
	code, out := p.push(p.Main, ours)
	says(t, code, 0, out)

	if _, err := command.New("git", "-C", p.Main, "merge", "-q", "other").CombinedOutput(); err == nil {
		t.Fatal("no conflict to resolve")
	}
	merged := commit(t, p.Main, "resolve", map[string]string{"f.txt": "zorblax token = " + fakeSecret() + "\n"})
	code, out = p.push(p.Main, merged)
	says(t, code, 1, out, "github-pat in 'f.txt' (commit "+merged[:8], "file 'f.txt' contains denylist term 'zorblax'")

	gitfixture.Git(t, p.Main, "reset", "-q", "--hard", ours)
	gitfixture.Git(t, p.Main, "checkout", "-qb", "a", "main~1")
	commit(t, p.Main, "a", map[string]string{"a.txt": "a\n"})
	gitfixture.Git(t, p.Main, "checkout", "-q", "main")
	gitfixture.Git(t, p.Main, "merge", "-q", "--no-commit", "a", "third")
	octopus := commit(t, p.Main, "octopus", map[string]string{"zorblax.txt": "token = " + fakeSecret() + "\n"})
	if parents := strings.Fields(gitfixture.Git(t, p.Main, "rev-list", "--parents", "-n1", "HEAD")); len(parents) != 4 {
		t.Fatalf("not a merge of three: %v", parents)
	}
	code, out = p.push(p.Main, octopus)
	says(t, code, 1, out, "github-pat in 'zorblax.txt'", "file name 'zorblax.txt' contains denylist term")
}

// A repository with no remote-tracking ref: every commit is new, the first one too, whatever git's settings show.
func TestAPushReadsNamesContentMessagesAndIdentities(t *testing.T) {
	p, list := scanned(t, everyScan)
	repo := filepath.Join(p.Root, "new repo")
	gitfixture.Git(t, p.Root, "init", "-q", "-b", "main", repo)
	for key, value := range map[string]string{"aft.denylist": list, "log.showRoot": "false", "diff.noprefix": "true", "format.pretty": "oneline"} {
		gitfixture.Git(t, repo, "config", key, value)
	}
	placeLauncher(t, repo)
	root := commit(t, repo, "start", map[string]string{
		"factory.toml":            everyScan,
		".gitignore":              ".fomo-bin/\n",
		"a né zorblax name.txt":   "",
		"a dir/it's binary.bin":   "\x00\xff\xfe ZORBLAX\n",
		"lat in.txt":              "caf\xe9 quuxnard\n",
		"keys.txt":                "token = " + fakeSecret() + "\n",
		"big.txt":                 strings.Repeat("x", 3<<20) + "zorblax\n",
		".gitattributes":          "*.bin -diff\n",
		"sub/more plain text.txt": "++ zorblax after two pluses\n",
	})
	code, out := p.push(repo, root)
	says(t, code, 1, out, "github-pat in 'keys.txt'", "file name 'a né zorblax name.txt'", "file 'a dir/it's binary.bin'",
		"file 'lat in.txt' contains denylist term 'quuxnard'", "file 'big.txt'", "file 'sub/more plain text.txt'")

	gitfixture.Git(t, repo, "rm", "-rq", "--cached", ".")
	gitfixture.Git(t, repo, "checkout", "-q", "--orphan", "clean")
	for _, name := range []string{"a né zorblax name.txt", "a dir", "lat in.txt", "keys.txt", "big.txt", "sub"} {
		if err := os.RemoveAll(filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_AUTHOR_EMAIL", "someone@example.com")
	t.Setenv("GIT_COMMITTER_EMAIL", "1+zorblax@users.noreply.github.com")
	// A submodule's path is a name too, whatever the machine says of showing submodules in a diff.
	gitfixture.Git(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+root+",quuxnard module")
	if err := os.Mkdir(filepath.Join(repo, "quuxnard module"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitfixture.Git(t, repo, "config", "diff.ignoreSubmodules", "all")
	other := commit(t, repo, "subject\n\n# quuxnard in the body", nil)
	code, out = p.push(repo, other)
	at := "commit " + other[:8]
	says(t, code, 1, out, at+" author email is not a users.noreply.github.com address", at+" committer identity contains denylist term 'zorblax'",
		at+" message contains denylist term 'quuxnard'", "file name 'quuxnard module' contains denylist term")
}

func TestAnAnnotatedTagIsReadAndARefToNoCommitIsRefused(t *testing.T) {
	p, _ := scanned(t, everyScan)
	gitfixture.Git(t, p.Main, "tag", "-a", "v1", "-m", "about zorblax")
	tag := gitfixture.Git(t, p.Main, "rev-parse", "v1")
	code, out := p.hook(p.Main, "pre-push", "refs/tags/v1 "+tag+" refs/tags/v1 "+zero+"\n", launcher.Source{})
	says(t, code, 1, out, "tag "+tag[:8]+" message contains denylist term 'zorblax'")
	tree := gitfixture.Git(t, p.Main, "rev-parse", "HEAD^{tree}")
	code, out = p.push(p.Main, tree)
	says(t, code, 1, out, "names no commit")
}

func TestAPartialCommitIsJudgedByItsOwnIndex(t *testing.T) {
	p, _ := scanned(t, everyScan)
	commit(t, p.Main, "two files", map[string]string{"one.txt": "one\n", "two.txt": "two\n"})
	if err := githooks.On(p.Main, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	gitfixture.Write(t, p.Main, "two.txt", "token = "+fakeSecret()+"\nzorblax\n")
	gitfixture.Git(t, p.Main, "add", "two.txt")
	gitfixture.Write(t, p.Main, "one.txt", "one again\n")
	gitfixture.Git(t, p.Main, "commit", "-qm", "one alone", "one.txt")

	gitfixture.Git(t, p.Main, "reset", "-q")
	gitfixture.Write(t, p.Main, "one.txt", "zorblax token = "+fakeSecret()+"\n")
	out, err := command.New("git", "-C", p.Main, "commit", "-qm", "one alone", "one.txt").CombinedOutput()
	if err == nil {
		t.Fatalf("the commit went through\n%s", out)
	}
	says(t, 1, 1, string(out), "github-pat in 'one.txt'", "staged file 'one.txt' contains denylist term 'zorblax'")
}

func TestAGitleaksThatIsMissingTooOldFailingOrUnreadableRefuses(t *testing.T) {
	p, _ := scanned(t, "[hooks]\n")
	standIn := standInGitleaksPath(t)
	for _, c := range []struct {
		name, mode, version, says string
		missing                   bool
		want                      int
	}{
		{name: "missing", missing: true, want: 1, says: "gitleaks is not installed: install gitleaks 8.30.1 or newer"},
		{name: "too old", version: "8.30.0", want: 1, says: "is older than 8.30.1: install"},
		{name: "no version", version: "version is set by build process", want: 1, says: "does not say its version"},
		{name: "failing", mode: "fails", want: 1, says: "gitleaks failed (exit 1)"},
		{name: "unreadable report", mode: "garbage", want: 1, says: "report cannot be read"},
		{name: "no report array", mode: "null", want: 1, says: "report cannot be read"},
		{name: "a git error it passed over", mode: "git-error", want: 1, says: "gitleaks reported an error"},
		{name: "newer", version: "v9.0.0"},
	} {
		t.Setenv(gitleaksMode, c.mode)
		t.Setenv(gitleaksVersion, c.version)
		var out strings.Builder
		m := machine(strings.NewReader(""), &out, launcher.Source{})
		m.LookPath = func(string) (string, error) {
			if c.missing {
				return "", exec.ErrNotFound
			}
			return standIn, nil
		}
		code := githooks.Run("pre-commit", nil, p.Main, m)
		t.Log(c.name)
		says(t, code, c.want, out.String(), c.says)
	}
}

func TestWithBothSettingsOffNoListAndNoAddressIsAskedFor(t *testing.T) {
	p := newProject(t, "[hooks]\n")
	id := commit(t, p.Main, "zorblax", map[string]string{"zorblax.txt": "zorblax\n"})
	gitfixture.Write(t, p.Main, "more.txt", "zorblax\n")
	gitfixture.Git(t, p.Main, "add", "more.txt")
	code, out := p.hook(p.Main, "pre-commit", "", launcher.Source{})
	says(t, code, 0, out)
	code, out = p.push(p.Main, id)
	says(t, code, 0, out)
}

func TestAPushWithNothingNewRunsNoScanAndNoStep(t *testing.T) {
	p := newProject(t, everyScan+"[[hooks.pre_push]]\nrun = [\"SELF\", \"step\"]\n")
	var out strings.Builder
	m := machine(strings.NewReader("refs/heads/main "+gitfixture.Git(t, p.Main, "rev-parse", "HEAD")+" refs/heads/x "+zero+"\n"), &out, launcher.Source{})
	m.LookPath = func(string) (string, error) { t.Error("gitleaks was looked for"); return "", exec.ErrNotFound }
	code := githooks.Run("pre-push", nil, p.Main, m)
	if code != 0 || out.Len() != 0 || p.runs() != nil {
		t.Fatalf("status %d\n%s", code, out.String())
	}
}
