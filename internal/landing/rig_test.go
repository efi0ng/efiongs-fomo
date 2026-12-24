package landing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

const (
	passScope   = `{"key":"full","tests":[],"uncovered":"","static":true}`
	releaseCeil = "2.0"
)

// settingsText is a project's factory.toml: the tables of other tools are there too, and ignored.
func settingsText(key, proof string) string {
	return fmt.Sprintf(`[other]
anything = 1

[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "scope.sh"]
scope_user = "scoper"
floor_paths = ["rules/**"]
floor_tests = ["t/rules_test"]
card_paths = ["docs/map/*.md"]
card_except = ["docs/map/README.md"]
audit_branch_prefix = "wip/audit-"
deploy_key = %q
deploy_key_proof = %q
bot_login = "the-bot[bot]"
bot_name = "The Bot"
bot_email = "bot@example.invalid"
spend_key = "MAX_SPEND_USD"
spend_default = 0.67
spend_ceiling = %s
suite_spend = 0.5
cards = ["Card A"]
prose_only = ["prose-only"]

[landing.limits]
scope_seconds = 20
git_seconds = 20
clone_seconds = 20
command_seconds = 20
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 3600
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2
`, key, proof, releaseCeil)
}

// rig is a project built by a test: a release checkout whose origin holds main, and a job folder.
type rig struct {
	t      *testing.T
	p      gitfixture.Project
	env    Env
	dir    string
	scopes int      // how many times the scope code ran
	said   []string // what the run said
}

func needSh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the scope code in these tests is a shell script")
	}
}

// newRig makes the project; extra files are committed on main with the defaults.
func newRig(t *testing.T, extra map[string]string) *rig {
	t.Helper()
	needSh(t)
	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "deploy")
	proof := filepath.Join(keyDir, "proof")
	os.WriteFile(key, []byte("KEY-BYTES"), 0o600)
	sum := sha256.Sum256([]byte("KEY-BYTES"))
	os.WriteFile(proof, []byte(hex.EncodeToString(sum[:])+"\n"), 0o600)
	files := map[string]string{
		"factory.toml":  settingsText(key, proof),
		"ci/start.sh":   "echo release start\n",
		"scope.sh":      "cat scope.json\n",
		"scope.json":    passScope,
		"docs/map/a.md": "a\n", "docs/map/README.md": "r\n", "app/x.txt": "x\n", "rules/r.txt": "r\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	r := &rig{t: t, p: gitfixture.New(t, files, nil), dir: t.TempDir()}
	s, err := Load(r.p.Main)
	if err != nil {
		t.Fatal(err)
	}
	r.env = Env{Settings: s, Release: r.p.Main, Dir: r.dir, Git: ExecGit, Host: Host{EUID: func() int { return 1000 }, Lookup: func(string) (int, bool) { return 0, false }},
		Environ: append(os.Environ(), "SECRET_TOKEN=job-secret"), Say: func(text string) { r.said = append(r.said, text) }}
	r.env.Run = func(ctx context.Context, c Command) Result {
		if c.Argv[0] == "sh" {
			r.scopes++
		}
		return ExecRunner(ctx, c)
	}
	return r
}

func (r *rig) git(args ...string) string { return gitfixture.Git(r.t, r.p.Main, args...) }

// write changes files in the release checkout's working tree.
func (r *rig) write(files map[string]string) {
	for k, v := range files {
		gitfixture.Write(r.t, r.p.Main, k, v)
	}
}

func (r *rig) commit(message string) string {
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", message)
	return r.git("rev-parse", "HEAD")
}

// onMain commits files on main and pushes it; the new head of main.
func (r *rig) onMain(files map[string]string) string {
	r.git("checkout", "-q", "main")
	r.write(files)
	head := r.commit("main change")
	r.git("push", "-q", "origin", "main")
	return head
}

// branch makes a branch from from (a ref) with the files changed, pushes it and leaves main checked out; its head.
func (r *rig) branch(name, from string, files map[string]string) string {
	r.git("checkout", "-q", "-B", name, from)
	r.write(files)
	head := r.commit(name + " change")
	r.git("push", "-q", "-f", "origin", name)
	r.git("checkout", "-q", "main")
	return head
}

func (r *rig) request(branch, head, base string) Request {
	return Request{Job: "job-1", Try: 1, Head: head, Base: base, Branch: branch, PR: 7, Plan: "plan-x", Target: "main"}
}

// noApprovedRevision leaves the copy with no origin target to read: the ref is gone and the fetch that would bring it back fails.
func (r *rig) noApprovedRevision() {
	r.git("update-ref", "-d", "refs/remotes/origin/main")
	real := r.env.Git
	r.env.Git = func(ctx context.Context, dir string, args ...string) (int, string) {
		if dir == r.env.Release && slices.Contains(args, "+refs/heads/main:refs/remotes/origin/main") {
			return 128, "fatal: unable to access origin"
		}
		return real(ctx, dir, args...)
	}
}

func (r *rig) mainHead() string { return r.git("rev-parse", "main") }

func scopeJSON(key, uncovered string, tests ...string) string {
	list := "[]"
	if len(tests) > 0 {
		list = `["` + strings.Join(tests, `","`) + `"]`
	}
	return fmt.Sprintf(`{"key":%q,"tests":%s,"uncovered":%q,"static":%t}`, key, list, uncovered, key != None)
}

func owned(state, description string) githubapp.Status {
	return githubapp.Status{State: state, Context: StatusContext, Description: description, Creator: "the-bot[bot]"}
}
