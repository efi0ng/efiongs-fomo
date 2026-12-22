package planworktree

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

const keyTable = `[keys]
SECRETS_FILES = { class = "place" }
SETTINGS_FILE = { class = "place" }
APP_PORT = { class = "place" }
APP_DATA = { class = "place" }
APP_NOTE = { class = "place" }
API_TOKEN = { class = "secret" }
CAP = { class = "setting", default = 1.5 }
`

const sourceEnv = "SECRETS_FILES=/keys/a.env;/keys/b.env\nSETTINGS_FILE=/keys/s.env\nFOMO_IDENTITY=agent-one\nAPP_PORT=8080\nAPP_DATA=/original/data\nAPP_NOTE=\"two words # here\"\nAPI_TOKEN=hunter2-secret\nCAP=9\nSTRAY=leftover\n"

func fixture(t *testing.T) (gitfixture.Project, planconf.Plan) {
	t.Helper()
	p := gitfixture.New(t,
		map[string]string{"keys.toml": keyTable, "README": "hello\n"},
		map[string]string{".env": sourceEnv, "bin/tool.exe": "exe", "bin/lib/x.dll": "dll", "bin/notes.txt": "n",
			".fomo-bin/fomo": "launcher", ".fomo-bin/fomo.exe": "launcher"})
	return p, planconf.Plan{
		Worktrees: "../worktrees", Base: "main", Data: "../data", DataKey: "APP_DATA",
		KeyTable: "keys.toml", KeyClass: "place",
		Copy: []planconf.CopyFile{
			{Path: "bin/tool.exe", OS: []string{"windows"}, Required: true},
			{Path: "bin/lib", OS: []string{"windows", "darwin"}},
			{Path: "bin/notes.txt"},
			{Path: "bin/optional.txt"},
		},
	}
}

func envKeys(t *testing.T, file string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		k, v, _ := strings.Cut(line, "=")
		out[k] = strings.Trim(v, `"`)
	}
	return out
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestNewMakesTheTreeAndKeepsTheMainConfigAlone(t *testing.T) {
	p, cfg := fixture(t)
	before := gitfixture.Git(t, p.Main, "config", "--local", "--list")
	var notes bytes.Buffer
	tree, err := New(Options{Main: p.Main, Plan: "alpha-1", Config: cfg, GOOS: "darwin", Stderr: &notes})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(p.Root, "worktrees", "alpha-1"); tree != want {
		t.Fatalf("tree %s, want %s", tree, want)
	}
	if got := gitfixture.Git(t, tree, "branch", "--show-current"); got != "wip/alpha-1" {
		t.Fatalf("branch %q", got)
	}
	// Claim 3: only the per-place keys, the pointers and the data key; no secret, no setting, no stray key.
	want := map[string]string{
		"SECRETS_FILES": "/keys/a.env;/keys/b.env", "SETTINGS_FILE": "/keys/s.env", "FOMO_IDENTITY": "agent-one", "APP_PORT": "8080",
		"APP_NOTE": "two words # here", "APP_DATA": filepath.Join(p.Root, "data", "alpha-1"),
	}
	got := envKeys(t, filepath.Join(tree, ".env"))
	if len(got) != len(want) {
		t.Fatalf(".env keys %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	// Claim 6: files for the running system only; a missing optional file is no error; a required one of another system is not needed.
	for name, want := range map[string]bool{"bin/lib/x.dll": true, "bin/notes.txt": true, "bin/tool.exe": false, "bin/optional.txt": false} {
		if exists(filepath.Join(tree, filepath.FromSlash(name))) != want {
			t.Errorf("%s present = %v, want %v", name, !want, want)
		}
	}
	if !exists(filepath.Join(tree, "logs")) {
		t.Error("no logs folder")
	}
	// Claim 4: the push identity is the worktree's own.
	settings := filepath.ToSlash(p.Main)
	if list := gitfixture.Git(t, tree, "config", "--worktree", "--list"); !strings.Contains(list, "credential.https://github.com.helper=\ncredential.https://github.com.helper=!\""+settings+"/.fomo-bin/fomo\" plan credential --settings-from \""+settings+"\"") {
		t.Fatalf("worktree config %q", list)
	}
	if push := gitfixture.Git(t, tree, "config", "--worktree", "remote.origin.pushurl"); push != p.Origin {
		t.Fatalf("pushurl %q", push)
	}
	after := gitfixture.Git(t, p.Main, "config", "--local", "--list")
	for _, line := range strings.Split(after, "\n") {
		if !strings.Contains(before, line) && line != "extensions.worktreeconfig=true" {
			t.Errorf("the main checkout's config gained %q", line)
		}
	}
	if strings.Contains(after, "credential") || strings.Contains(after, "pushurl") {
		t.Errorf("the main checkout's config names a helper or push url:\n%s", after)
	}
}

func TestNewSettingsFromIsInTheWorktreeConfigOnly(t *testing.T) {
	p, cfg := fixture(t)
	cfg.KeyTable, cfg.KeyClass, cfg.Data, cfg.DataKey, cfg.Copy = "", "", "", "", nil
	starting := t.TempDir()
	gitfixture.Write(t, starting, ".fomo-bin/fomo.exe", "launcher")
	tree, err := New(Options{Main: p.Main, Plan: "beta", Config: cfg, SettingsFrom: starting, GOOS: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	// Without a key table the identity and the pointers are still kept, and nothing else.
	if got := envKeys(t, filepath.Join(tree, ".env")); len(got) != 3 || got["FOMO_IDENTITY"] != "agent-one" || got["SECRETS_FILES"] != "/keys/a.env;/keys/b.env" || got["SETTINGS_FILE"] != "/keys/s.env" {
		t.Errorf("a project with no key table got .env keys %v", got)
	}
	helper := gitfixture.Git(t, tree, "config", "--worktree", "--get-all", "credential.https://github.com.helper")
	if !strings.Contains(helper, filepath.ToSlash(starting)+`/.fomo-bin/fomo.exe" plan credential --settings-from "`+filepath.ToSlash(starting)+`"`) {
		t.Fatalf("helper %q", helper)
	}
	if strings.Contains(gitfixture.Git(t, p.Main, "config", "--local", "--list"), filepath.ToSlash(starting)) {
		t.Error("the settings checkout's path reached the main checkout's config")
	}
	if strings.Contains(gitfixture.Git(t, tree, "ls-files"), "fomo-bin") {
		t.Error("the settings path reached a tracked file")
	}
}

func TestNewRefusesBeforeMakingAnything(t *testing.T) {
	p, cfg := fixture(t)
	gitfixture.Git(t, p.Main, "branch", "wip/taken")
	taken := gitfixture.Git(t, p.Main, "rev-parse", "wip/taken")
	gitfixture.Write(t, p.Root, "worktrees/folder/keep.txt", "mine")
	cases := []struct {
		name, plan, want string
		change           func() func()
	}{
		{"name", "Bad_Name", "use lower-case", nil},
		{"leading hyphen", "-x", "use lower-case", nil},
		{"branch exists", "taken", "branch wip/taken already exists", nil},
		{"folder exists", "folder", "already exists", nil},
		{"no .env", "e1", ".env is missing", moved(p.Main, ".env")},
		{"no required file", "e2", "tool.exe is missing", moved(p.Main, "bin/tool.exe")},
		{"no key table", "e3", "key_table", moved(p.Main, "keys.toml")},
		{"no launcher", "e4", "fomo.exe is missing: run fomo-agents install", moved(p.Main, ".fomo-bin/fomo.exe")},
	}
	for _, c := range cases {
		var restore func()
		if c.change != nil {
			restore = c.change()
		}
		_, err := New(Options{Main: p.Main, Plan: c.plan, Config: cfg, GOOS: "windows"})
		if restore != nil {
			restore()
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: error %v, want it to contain %q", c.name, err, c.want)
		}
	}
	if _, err := New(Options{Main: p.Main, Plan: "x", Config: cfg, SettingsFrom: filepath.Join(p.Root, "nowhere"), GOOS: "linux"}); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("a settings checkout that is no folder gave %v", err)
	}
	// Claim 5's other half: what was already there is still there, and nothing else was made.
	if got := gitfixture.Git(t, p.Main, "rev-parse", "wip/taken"); got != taken {
		t.Error("the existing branch moved")
	}
	if b, _ := os.ReadFile(filepath.Join(p.Root, "worktrees", "folder", "keep.txt")); string(b) != "mine" {
		t.Error("the existing folder was changed")
	}
	if got := gitfixture.Git(t, p.Main, "branch", "--list", "wip/*"); strings.Count(got, "wip/") != 1 {
		t.Errorf("branches %q", got)
	}
	entries, _ := os.ReadDir(filepath.Join(p.Root, "worktrees"))
	if len(entries) != 1 {
		t.Errorf("the worktrees folder holds %d entries, want only the existing one", len(entries))
	}
}

func pushWork(t *testing.T, p gitfixture.Project, branch, file string) string {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "other")
	gitfixture.Git(t, p.Root, "clone", p.Origin, clone)
	gitfixture.Git(t, clone, "checkout", "-b", branch)
	gitfixture.Write(t, clone, file, "work")
	gitfixture.Git(t, clone, "add", "-A")
	gitfixture.Git(t, clone, "commit", "-m", "pushed work")
	gitfixture.Git(t, clone, "push", "origin", branch)
	return gitfixture.Git(t, clone, "rev-parse", "HEAD")
}

func TestNewStartPoint(t *testing.T) {
	t.Run("carries on from pushed work", func(t *testing.T) {
		p, cfg := fixture(t)
		pushed := pushWork(t, p, "wip/gamma", "from-pod.txt")
		var notes bytes.Buffer
		tree, err := New(Options{Main: p.Main, Plan: "gamma", Config: cfg, GOOS: "linux", Stderr: &notes})
		if err != nil {
			t.Fatal(err)
		}
		if got := gitfixture.Git(t, tree, "rev-parse", "HEAD"); got != pushed || !exists(filepath.Join(tree, "from-pod.txt")) {
			t.Errorf("HEAD %s, want the pushed %s", got, pushed)
		}
		if notes.String() != "carrying on from origin/wip/gamma\n" {
			t.Errorf("stderr %q", notes.String())
		}
	})
	t.Run("a landed branch starts from the base", func(t *testing.T) {
		p, cfg := fixture(t)
		gitfixture.Git(t, p.Main, "push", "origin", "main:refs/heads/wip/delta") // on the base already: no work of its own
		var notes bytes.Buffer
		tree, err := New(Options{Main: p.Main, Plan: "delta", Config: cfg, GOOS: "linux", Stderr: &notes})
		if err != nil {
			t.Fatal(err)
		}
		if gitfixture.Git(t, tree, "rev-parse", "HEAD") != gitfixture.Git(t, p.Main, "rev-parse", "main") || notes.Len() != 0 {
			t.Errorf("not from the base; stderr %q", notes.String())
		}
	})
	t.Run("a stale local base starts from origin's tip", func(t *testing.T) {
		p, cfg := fixture(t)
		other := filepath.Join(t.TempDir(), "other")
		gitfixture.Git(t, p.Root, "clone", p.Origin, other)
		gitfixture.Write(t, other, "newer.txt", "later")
		gitfixture.Git(t, other, "add", "-A")
		gitfixture.Git(t, other, "commit", "-m", "later")
		gitfixture.Git(t, other, "push", "origin", "main")
		tip := gitfixture.Git(t, other, "rev-parse", "HEAD")
		tree, err := New(Options{Main: p.Main, Plan: "stale", Config: cfg, GOOS: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		if got := gitfixture.Git(t, tree, "rev-parse", "HEAD"); got != tip || !exists(filepath.Join(tree, "newer.txt")) {
			t.Errorf("HEAD %s, want origin's tip %s", got, tip)
		}
		if up := exec.Command("git", "-C", tree, "rev-parse", "--abbrev-ref", "@{upstream}"); up.Run() == nil {
			t.Error("the new branch tracks a remote branch")
		}
	})
	t.Run("a pushed branch already on a newer base is judged against origin's base", func(t *testing.T) {
		p, cfg := fixture(t)
		pushed := pushWork(t, p, "wip/landed", "from-pod.txt")
		gitfixture.Git(t, p.Main, "fetch", "origin")
		gitfixture.Git(t, p.Main, "push", "origin", pushed+":refs/heads/main") // landed on origin; local main is behind
		var notes bytes.Buffer
		tree, err := New(Options{Main: p.Main, Plan: "landed", Config: cfg, GOOS: "linux", Stderr: &notes})
		if err != nil {
			t.Fatal(err)
		}
		if notes.Len() != 0 || gitfixture.Git(t, tree, "rev-parse", "HEAD") != pushed {
			t.Errorf("stderr %q, HEAD %s", notes.String(), gitfixture.Git(t, tree, "rev-parse", "HEAD"))
		}
	})
	t.Run("origin cannot be asked", func(t *testing.T) {
		p, cfg := fixture(t)
		gitfixture.Git(t, p.Main, "remote", "set-url", "origin", filepath.Join(p.Root, "gone.git"))
		_, err := New(Options{Main: p.Main, Plan: "eps", Config: cfg, GOOS: "linux"})
		if err == nil || !strings.Contains(err.Error(), "origin could not be asked") {
			t.Fatalf("error %v", err)
		}
		if exists(filepath.Join(p.Root, "worktrees", "eps")) || gitfixture.Git(t, p.Main, "branch", "--list", "wip/eps") != "" {
			t.Error("something was made")
		}
	})
}

func TestFailedNewRemovesWhatItMade(t *testing.T) {
	p, cfg := fixture(t)
	gitfixture.Git(t, p.Main, "branch", "wip/other")
	gitfixture.Write(t, p.Root, "worktrees/neighbour/keep.txt", "mine")
	// A folder where the base commit has a file: the copy fails after the worktree exists.
	if err := os.Remove(filepath.Join(p.Main, "README")); err != nil {
		t.Fatal(err)
	}
	gitfixture.Write(t, p.Main, "README/inner.txt", "x")
	cfg.Copy = []planconf.CopyFile{{Path: "README"}}
	_, err := New(Options{Main: p.Main, Plan: "zeta", Config: cfg, GOOS: "linux"})
	if err == nil || strings.Contains(err.Error(), "worktree add") {
		t.Fatalf("error %v, want a failure after the worktree was made", err)
	}
	if exists(filepath.Join(p.Root, "worktrees", "zeta")) {
		t.Error("the worktree folder is still there")
	}
	if got := gitfixture.Git(t, p.Main, "branch", "--list", "wip/*"); strings.TrimSpace(got) != "wip/other" {
		t.Errorf("branches %q, want only wip/other", got)
	}
	if strings.Contains(gitfixture.Git(t, p.Main, "worktree", "list"), "zeta") {
		t.Error("git still lists the worktree")
	}
	if b, _ := os.ReadFile(filepath.Join(p.Root, "worktrees", "neighbour", "keep.txt")); string(b) != "mine" {
		t.Error("a neighbouring folder was touched")
	}
	// The same plan can be made once the cause is gone.
	cfg.Copy = nil
	if _, err := New(Options{Main: p.Main, Plan: "zeta", Config: cfg, GOOS: "linux"}); err != nil {
		t.Fatalf("a second run: %v", err)
	}
}

func TestFailedWorktreeAddLeavesAnotherRunsWork(t *testing.T) {
	p, cfg := fixture(t)
	var tree string
	hook := func() { // another run makes the branch and the worktree after this run's checks
		tree = filepath.Join(p.Root, "worktrees", "racer")
		gitfixture.Git(t, p.Main, "worktree", "add", "-b", "wip/racer", tree, "main")
		gitfixture.Write(t, tree, "their-work.txt", "theirs")
	}
	_, err := New(Options{Main: p.Main, Plan: "racer", Config: cfg, GOOS: "linux", afterCheck: hook})
	if err == nil || !strings.Contains(err.Error(), "worktree add failed") {
		t.Fatalf("error %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(tree, "their-work.txt")); string(b) != "theirs" {
		t.Error("the other run's worktree was removed")
	}
	if gitfixture.Git(t, p.Main, "branch", "--list", "wip/racer") == "" {
		t.Error("the other run's branch was deleted")
	}
	if !strings.Contains(gitfixture.Git(t, p.Main, "worktree", "list"), "racer") {
		t.Error("git no longer lists the other run's worktree")
	}
}

// moved hides name of the main checkout until the returned function puts it back.
func moved(main, name string) func() func() {
	from := filepath.Join(main, filepath.FromSlash(name))
	return func() func() {
		_ = os.Rename(from, from+".off")
		return func() { _ = os.Rename(from+".off", from) }
	}
}
