package job_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker/job"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

const (
	head       = "0123456789abcdef0123456789abcdef01234567"
	clientID   = "Iv1.CLIENTID0123456789"
	pemLine    = "PEM-LINE-ABCDEFGHIJKLMNOPQRST"
	modelKey   = "MODEL-KEY-VALUE-0123456789"
	deployText = "DEPLOY-KEY-TEXT-0123456789ABCDEF"
	runID      = "20261221-030000"
)

const auditSettings = `protected = ["quality-profile.md"]
branch_prefix = "map-caretaker/"
card_dir = "docs/map"
principles_card = "principles.md"
map_prompt = "tools/map-prompt.md"
invariant_prompt = "tools/invariant-prompt.md"
word_limit_command = "printf '%s 3 100\n'"

[[checks]]
name = "map"
command = "true"
`

const sessionSettings = `model = "gpt-test"
harness = "opencode"
model_key_env = "MODEL_KEY"
wait_minutes = 5
renew_minutes = 5
inactive_minutes = 15
model_cap_usd = 1.00
pod_cap_usd = 0.50
work_dir = "/work/review"
base_branch = "master"
work_user = "agent"
record_dir = "records"

[model_login]
subject = "models.login"

[git]
repo_url = "https://example.test/acme/project.git"
author_name = "a"
author_email = "a@example.test"

[commands]
setup = "true"
install = "true"
check = "true"
run = 'XDG_DATA_HOME="$REVIEW_PASS_DIR/data" true'
after = "map-caretaker submit --card @CARD@"
second_prompt = "map-caretaker invariant-prompt --card @CARD@"

[limits]
setup_seconds = 300
install_seconds = 300
harness_seconds = 840
after_seconds = 180
second_seconds = 600

[[secret_files]]
env = "MAP_CARETAKER_APP_KEY"
file = "/work/review/keys/app.pem"

[[secret_files]]
env = "MAP_CARETAKER_CLIENT_ID"
file = "/work/review/keys/client_id"
`

// rig is a box's folder, a fake git that "fetches" the repository's files, and a fake review that ends as the test says.
type rig struct {
	t            *testing.T
	dir          string
	opts         job.Options
	files        map[string]string // the repository at the target's head
	env          map[string]string
	fetchErr     error
	pullFetchErr error
	diffText     string
	pullFetches  [][]string
	realGit      func(ctx context.Context, dir string, env []string, args ...string) (string, error) // when set, git runs for real
	pull         job.PullReader
	// review is what the fake does: it may write the files a session leaves, and gives its exit status.
	review   func(r *rig, argv []string, out func(string)) (int, error)
	argv     []string
	environ  []string
	said     []string
	launched int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	pem := write("app.pem", "-----BEGIN KEY-----\n"+pemLine+"\n-----END KEY-----\n")
	secrets := write("secrets.env", "CLIENT_ID="+clientID+"\nKEY_FILE="+pem+"\nMODEL_KEY="+modelKey+"\n")
	r := &rig{t: t, dir: dir, env: map[string]string{}, files: map[string]string{
		"tools/audit.toml": auditSettings, "tools/session.toml": sessionSettings, "tools/map-prompt.md": "Audit the card.\n\n## Cards\n",
		"tools/invariant-prompt.md": "Judge.\n\n## Cards\n", "docs/map/a.md": "# A\n", "docs/map/quality-profile.md": "# Q\n", "docs/map/principles.md": "# P\n"},
		opts: job.Options{Dir: dir, RunID: runID, Card: "a.md", Project: filepath.Join(dir, "project"), Repo: "git@example.test:acme/project.git",
			Session: "tools/session.toml", SecretsFile: secrets, Names: job.Names{ClientID: "CLIENT_ID", KeyFile: "KEY_FILE", ModelKey: "MODEL_KEY"},
			PodCapEnv: "POD_CAP", ModelCapEnv: "MODEL_CAP", Review: "/bin/review", PoolLogin: "/creds", DeployKey: write("deploy", deployText+"\n"), Program: "map-caretaker"}}
	r.project("master")
	return r
}

// project writes the factory.toml of the project's copy, whose base is the branch audited.
func (r *rig) project(base string) {
	r.t.Helper()
	if err := os.MkdirAll(r.opts.Project, 0o755); err != nil {
		r.t.Fatal(err)
	}
	text := strings.Replace(projectFactory, `base = "master"`, `base = "`+base+`"`, 1) + projectCaretaker
	if err := os.WriteFile(filepath.Join(r.opts.Project, "factory.toml"), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	if r.realGit != nil {
		return r.realGit(ctx, dir, env, args...)
	}
	switch args[0] {
	case "fetch":
		if strings.HasPrefix(args[len(args)-1], "refs/pull/") {
			r.pullFetches = append(r.pullFetches, args)
			return "", r.pullFetchErr
		}
		if r.fetchErr != nil {
			return "", r.fetchErr
		}
		for name, text := range r.files {
			file := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				r.t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				r.t.Fatal(err)
			}
		}
	case "rev-parse":
		return head, nil
	case "diff":
		if args[1] == "--name-status" {
			return "", nil
		}
		return r.diffText, nil
	}
	return "", nil
}

func (r *rig) run() audit.Answer {
	r.t.Helper()
	deps := job.Deps{Getenv: func(k string) string { return r.env[k] }, Environ: func() []string { return []string{"PATH=/bin"} },
		Now: func() time.Time { return time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC) }, Git: r.git, Pull: r.pull, Say: func(s string) { r.said = append(r.said, s) },
		Launch: func(_ context.Context, _ string, argv, env []string, out func(string)) (int, error) {
			r.launched++
			r.argv, r.environ = argv, env
			return r.review(r, argv, out)
		}}
	a, err := job.Run(context.Background(), r.opts, deps)
	if err != nil {
		r.t.Fatal(err)
	}
	var onDisk audit.Answer
	data, err := os.ReadFile(filepath.Join(r.dir, "map-caretaker", audit.AnswerName))
	if err != nil || json.Unmarshal(data, &onDisk) != nil {
		r.t.Fatalf("the answer is not on disk: %v", err)
	}
	if got, want := marshal(onDisk), marshal(a); got != want {
		r.t.Fatalf("the answer on disk differs:\n%s\n%s", got, want)
	}
	return a
}

func marshal(a audit.Answer) string { data, _ := json.Marshal(a); return string(data) }

// arg is the value after a flag in the review's command line.
func arg(argv []string, flag string) string {
	for i, a := range argv {
		if a == flag && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

// session is what a session that ran leaves: its result file and the record with the audit's own result.
func session(r *rig, argv []string, review result.Result, audited *mapcaretaker.Result) {
	cfg, err := config.LoadSession(arg(argv, "--config"))
	if err != nil {
		r.t.Fatal(err)
	}
	review.Record = filepath.Join(cfg.RecordDir, "run-1")
	if err := os.MkdirAll(review.Record, 0o755); err != nil {
		r.t.Fatal(err)
	}
	if audited != nil {
		if err := mapcaretaker.WriteResult(filepath.Join(review.Record, "map-caretaker-result.json"), *audited); err != nil {
			r.t.Fatal(err)
		}
	}
	data, _ := json.Marshal(review)
	if err := os.WriteFile(arg(argv, "--result"), data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// Claim: a key or a protected list that is missing, a bad or too high cap, a card that is protected, or settings that could not publish are refused with
// the reason before anything is leased (the review is never started), and the answer is written whatever happens.
func TestAMissingKeyOrAnOpenProtectedListIsRefusedBeforeAPodIsLeased(t *testing.T) {
	cases := map[string]struct {
		change func(*rig)
		want   string
	}{
		"no client id":       {func(r *rig) { r.opts.Names.ClientID = "ABSENT" }, "ABSENT is not in the secrets file"},
		"no model key named": {func(r *rig) { r.opts.Names.ModelKey = "ABSENT" }, "ABSENT is not in the secrets file"},
		"no key file path":   {func(r *rig) { r.opts.Names.KeyFile = "ABSENT" }, "ABSENT is not in the secrets file"},
		"key file missing":   {func(r *rig) { _ = os.Remove(filepath.Join(r.dir, "app.pem")) }, "KEY_FILE names a key file that is missing or empty"},
		"no secrets file":    {func(r *rig) { r.opts.SecretsFile = filepath.Join(r.dir, "none.env") }, "secrets file cannot be read"},
		"protected is empty": {func(r *rig) {
			r.files["tools/audit.toml"] = strings.Replace(auditSettings, `["quality-profile.md"]`, `[]`, 1)
		}, "protect no card"},
		"protected card":    {func(r *rig) { r.opts.Card = "quality-profile.md" }, "quality-profile.md is protected"},
		"the principles":    {func(r *rig) { r.opts.Card = "principles.md" }, "principles.md is protected"},
		"no such card":      {func(r *rig) { r.opts.Card = "gone.md" }, "gone.md is not a card"},
		"bad run id":        {func(r *rig) { r.opts.RunID = "today" }, "not one the schedule gives"},
		"cap not a number":  {func(r *rig) { r.env["POD_CAP"] = "a lot" }, "POD_CAP is not a dollar amount"},
		"cap zero":          {func(r *rig) { r.env["MODEL_CAP"] = "0" }, "MODEL_CAP is not a dollar amount"},
		"cap above ceiling": {func(r *rig) { r.env["POD_CAP"] = "0.51" }, "POD_CAP is not a dollar amount above 0 and at most the session settings' 0.50"},
		"cap not finite":    {func(r *rig) { r.env["MODEL_CAP"] = "NaN" }, "MODEL_CAP is not a dollar amount"},
		"card not in commands": {func(r *rig) {
			r.files["tools/session.toml"] = strings.Replace(sessionSettings, "submit --card @CARD@", "submit", 1)
		}, "do not name the card"},
		"run outside the pass folder": {func(r *rig) {
			r.files["tools/session.toml"] = strings.Replace(sessionSettings, `XDG_DATA_HOME="$REVIEW_PASS_DIR/data" `, "", 1)
		}, "run command does not keep OpenCode's data under $REVIEW_PASS_DIR/data"},
		"no work user": {func(r *rig) {
			r.files["tools/session.toml"] = strings.Replace(sessionSettings, `work_user = "agent"`, "", 1)
		}, "name no work_user"},
		"cannot publish": {func(r *rig) {
			r.files["tools/session.toml"] = strings.Replace(sessionSettings, "MAP_CARETAKER_CLIENT_ID", "OTHER_ID", 1)
		}, "the pod could not publish"},
		"other base branch": {func(r *rig) { r.project("main") }, `base_branch is "master", not the target "main"`},
		"head not fetched":  {func(r *rig) { r.fetchErr = errors.New("host unreachable") }, "head of master could not be fetched: git fetch: host unreachable"},
	}
	for name, c := range cases {
		r := newRig(t)
		r.review = func(*rig, []string, func(string)) (int, error) { return 0, nil }
		c.change(r)
		a := r.run()
		if r.launched != 0 || !strings.Contains(a.Refused, c.want) || a.Result != nil || a.CostUSD != nil || a.Card != r.opts.Card {
			t.Errorf("%s: launched %d, answer %+v, want a refusal naming %q", name, r.launched, a, c.want)
		}
	}
}

// Claim: each way the session can end gives the answer the schedule reads: a result with the session's harness, model and cost; no pod; a refusal; a run that
// paid for a pod and left nothing (no cost claimed); a session that did not run; and a session whose after command left no result.
func TestEachWayTheSessionEndsGivesTheAnswerTheScheduleReads(t *testing.T) {
	pr := mapcaretaker.Result{Status: mapcaretaker.StatusPR, PR: 41, URL: "https://example.test/pull/41", Branch: "map-caretaker/2026-12-21", Head: head, Cards: []string{"docs/map/a.md"}}
	ran := func(route string) result.Result {
		return result.Result{Ran: true, Harness: "opencode", Model: "gpt-test", ModelRoute: route, Cost: result.Cost{ChargedUSD: 0.21, ModelUSD: 0.40},
			Session: &result.Session{AfterRan: true}}
	}
	cost := func(a audit.Answer) float64 {
		if a.CostUSD == nil {
			return -1
		}
		return *a.CostUSD
	}
	cases := map[string]struct {
		end   func(r *rig, argv []string, out func(string)) (int, error)
		check func(t *testing.T, a audit.Answer)
	}{
		"a subscription run": {func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, ran("subscription"), &pr)
			return 0, nil
		},
			func(t *testing.T, a audit.Answer) {
				if a.Result == nil || a.Result.PR != 41 || a.Result.Harness != "opencode" || a.Result.Model != "gpt-test" || a.Result.ModelUSD != 0 || cost(a) != 0.21 || a.Cause != "" {
					t.Errorf("%+v %+v", a, a.Result)
				}
			}},
		"a paid run": {func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, ran("paid"), &pr)
			return 0, nil
		},
			func(t *testing.T, a audit.Answer) {
				if a.Result == nil || a.Result.ModelUSD != 0.40 || cost(a) != 0.61 {
					t.Errorf("%+v %+v", a, a.Result)
				}
			}},
		"the audit stopped": {func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, ran("subscription"), &mapcaretaker.Result{Status: mapcaretaker.StatusStopped, Cause: mapcaretaker.CauseGuard, Reason: "x"})
			return 0, nil
		}, func(t *testing.T, a audit.Answer) {
			if a.Result == nil || a.Result.Status != mapcaretaker.StatusStopped || a.Result.Harness != "opencode" {
				t.Errorf("%+v", a)
			}
		}},
		"no pod": {func(_ *rig, _ []string, out func(string)) (int, error) {
			out("review: no pod: the pool is full")
			return 3, nil
		},
			func(t *testing.T, a audit.Answer) {
				if !strings.Contains(a.NoPod, "the pool is full") || a.Refused != "" || a.CostUSD != nil {
					t.Errorf("%+v", a)
				}
			}},
		"the model login is out": {func(_ *rig, _ []string, out func(string)) (int, error) {
			out("review: not run (the Monitor did not answer)")
			return 3, nil
		}, func(t *testing.T, a audit.Answer) {
			if !strings.Contains(a.Refused, "the Monitor did not answer") || a.NoPod != "" {
				t.Errorf("%+v", a)
			}
		}},
		"a pod may have been paid": {func(_ *rig, _ []string, out func(string)) (int, error) {
			out("review: the broker went away")
			return 1, nil
		},
			func(t *testing.T, a audit.Answer) {
				if !strings.Contains(a.Cause, "a pod may have been paid for") || a.CostUSD != nil || a.Result != nil || a.Refused != "" {
					t.Errorf("%+v", a)
				}
			}},
		"it was stopped": {func(*rig, []string, func(string)) (int, error) { return -1, context.Canceled },
			func(t *testing.T, a audit.Answer) {
				if !strings.Contains(a.Cause, "stopped") || a.CostUSD != nil {
					t.Errorf("%+v", a)
				}
			}},
		"it did not run": {func(r *rig, argv []string, _ func(string)) (int, error) {
			res := ran("subscription")
			res.Ran, res.NotRun = false, "the model spend cap was reached"
			session(r, argv, res, nil)
			return 1, nil
		}, func(t *testing.T, a audit.Answer) {
			if !strings.Contains(a.Cause, "the model spend cap was reached") || cost(a) != 0.21 || a.Result != nil {
				t.Errorf("%+v", a)
			}
		}},
		"no result of the audit": {func(r *rig, argv []string, _ func(string)) (int, error) {
			res := ran("subscription")
			res.Session = &result.Session{AfterRan: true, AfterExit: 2, AfterOutput: "map-caretaker: no clone\n"}
			session(r, argv, res, nil)
			return 0, nil
		}, func(t *testing.T, a audit.Answer) {
			if !strings.Contains(a.Cause, "after command exited 2") || !strings.Contains(a.Cause, "no clone") || cost(a) != 0.21 || a.Result != nil {
				t.Errorf("%+v", a)
			}
		}},
	}
	for name, c := range cases {
		r := newRig(t)
		stale := filepath.Join(r.dir, "map-caretaker", audit.AnswerName)
		if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil || os.WriteFile(stale, []byte(`{"started":"2020-01-01T00:00:00Z"}`), 0o644) != nil {
			t.Fatal(err)
		}
		r.review = c.end
		a := r.run()
		if a.Started != "2026-12-21T03:00:00Z" || a.Card != "a.md" || r.launched != 1 {
			t.Errorf("%s: answer %+v, launched %d", name, a, r.launched)
		}
		t.Run(name, func(t *testing.T) { c.check(t, a) })
	}
}

// Claim: no key's text is on the review's command line or in anything the job says or leaves; the review gets them in its environment.
func TestNoKeyIsOnACommandLineInAnOutputOrInAnythingTheJobLeaves(t *testing.T) {
	r := newRig(t)
	r.review = func(r *rig, argv []string, out func(string)) (int, error) {
		for _, secret := range []string{clientID, pemLine, modelKey, deployText} {
			out("the pod said " + secret)
		}
		res := result.Result{Ran: true, Cost: result.Cost{ChargedUSD: 0.1}, Session: &result.Session{AfterRan: true, AfterExit: 1, AfterOutput: "after printed " + pemLine + " and " + clientID}}
		session(r, argv, res, nil)
		return 0, nil
	}
	a := r.run()
	secrets := []string{clientID, pemLine, modelKey, deployText}
	for _, secret := range secrets {
		for _, word := range r.argv {
			if strings.Contains(word, secret) {
				t.Errorf("%q is on the command line", secret)
			}
		}
	}
	env := strings.Join(r.environ, "\n")
	if !strings.Contains(env, "MAP_CARETAKER_APP_KEY=-----BEGIN KEY-----\n"+pemLine) || !strings.Contains(env, job.ClientIDEnv+"="+clientID) || !strings.Contains(env, "MODEL_KEY="+modelKey) {
		t.Errorf("the session does not get its keys in its environment: %q", env)
	}
	left := strings.Join(r.said, "\n") + marshal(a) + job.Summary(a)
	err := filepath.WalkDir(filepath.Join(r.dir, "map-caretaker"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(path) == "result.json" { // the review's own file, which the review scrubs
			return err
		}
		data, err := os.ReadFile(path)
		left += string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(left, secret) {
			t.Errorf("%q is in what the job said or left", secret)
		}
	}
	if !strings.Contains(left, "the pod said [key removed]") || !strings.Contains(a.Cause, "after printed [key removed] and [key removed]") {
		t.Errorf("the output is not kept scrubbed: %q", a.Cause)
	}
}

// The session is started for this run: its origin names the run, the card is written into the pod's commands, the head is the target's, and the caps are the
// settings' (at most the session file's own), written into a session file kept in the run's folder.
func TestTheSessionIsStartedForTheRunsCardAtTheTargetsHeadWithTheSettingsCaps(t *testing.T) {
	r := newRig(t)
	r.env["POD_CAP"] = "0.25"
	release := t.TempDir() // the daemon's checkout, with the note of the release it runs
	if err := os.WriteFile(filepath.Join(release, ".fomo.running"), []byte("v5.1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.opts.ReleaseFrom = release
	r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
		session(r, argv, result.Result{Ran: true}, nil)
		return 0, nil
	}
	r.run()
	for flag, want := range map[string]string{"--host-package": "v5.1.0", "--plan": "map-caretaker", "--branch": "master", "--head": head, "--asked-by": "schedule", "--asked-for": "map-caretaker " + runID,
		"--pool-login": "/creds", "--deploy-key-file": r.opts.DeployKey} {
		if got := arg(r.argv, flag); got != want {
			t.Errorf("%s is %q, want %q", flag, got, want)
		}
	}
	cfg, err := config.LoadSession(arg(r.argv, "--config"))
	if err != nil || cfg.PodCapUSD != 0.25 || cfg.ModelCapUSD != 1.0 || !strings.HasPrefix(cfg.RecordDir, filepath.Join(r.dir, "map-caretaker", "run")) {
		t.Errorf("the session file: %+v, %v", cfg, err)
	}
	if cfg.Commands.After != "map-caretaker submit --card a.md" || cfg.Commands.SecondPrompt != "map-caretaker invariant-prompt --card a.md" {
		t.Errorf("the card is not in the commands: %+v", cfg.Commands)
	}
	prompt, err := os.ReadFile(arg(r.argv, "--prompt"))
	if err != nil || !strings.Contains(string(prompt), "map-caretaker accept --settings tools/audit.toml --card a.md --report -") || !strings.HasSuffix(string(prompt), "## Cards\ndocs/map/a.md\n") {
		t.Errorf("the prompt: %v\n%s", err, prompt)
	}
}

// Claim: a trial run's after command is told it is a trial, so the pod publishes nothing; an ordinary run's is not.
func TestATrialRunsSubmitIsToldItIsATrial(t *testing.T) {
	for _, trial := range []bool{false, true} {
		r := newRig(t)
		r.opts.Trial = trial
		r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, result.Result{Ran: true}, nil)
			return 0, nil
		}
		r.run()
		cfg, err := config.LoadSession(arg(r.argv, "--config"))
		if err != nil || strings.HasSuffix(cfg.Commands.After, " --trial") != trial {
			t.Errorf("trial %v: after is %q, %v", trial, cfg.Commands.After, err)
		}
	}
}

const projectCaretaker = "\n[[daemon.caretaker]]\nname = \"map\"\nsettings = \"tools/audit.toml\"\npriority = \"low\"\n"

// projectFactory is a project's factory.toml with no caretaker table.
const projectFactory = `[plan]
worktrees = "../w"
base = "master"

[landing]
start_script = "ci/start.sh"
scope_command = ["/usr/bin/scope"]
scope_user = "scope"
floor_paths = ["ci/**"]
floor_tests = ["t/test_scope.py"]
card_paths = ["docs/map/?*.md"]
deploy_key = "/srv/box/.ssh/deploy"
deploy_key_proof = "/etc/box-deploy.sha256"
bot_login = "example-bot[bot]"
bot_name = "example-bot[bot]"
bot_email = "1+example-bot[bot]@users.noreply.example.test"
spend_key = "SPEND_CAP"
spend_default = 0.67
spend_ceiling = 2.00
suite_spend = 0.67
cards = ["Example Card"]

[landing.limits]
scope_seconds = 120
git_seconds = 120
clone_seconds = 600
command_seconds = 300
ready_seconds = 300
renting_seconds = 900
pod_cap_seconds = 1652
renew_seconds = 300
poll_seconds = 5
grace_seconds = 20
max_failed_starts = 5
removed_before_use = 2
min_free_cpus = 8
max_slowdown = 2

[daemon]
owner = "owner"
accept_label = "accept"
result_marker = "r"
review_marker = "v"
head_result_marker = "h"
session_bot = "dev[bot]"
`

// The job takes the branch and the settings file from the factory.toml of the project's copy, and refuses a copy that
// names no caretaker before anything is leased.
func TestAProjectCopyNamesTheBranchAndTheSettingsFile(t *testing.T) {
	for name, caretaker := range map[string]string{"named": projectCaretaker, "none": ""} {
		r := newRig(t)
		if err := os.WriteFile(filepath.Join(r.opts.Project, "factory.toml"), []byte(projectFactory+caretaker), 0o600); err != nil {
			t.Fatal(err)
		}
		r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
			session(r, argv, result.Result{Ran: true}, nil)
			return 0, nil
		}
		a := r.run()
		if caretaker == "" {
			if r.launched != 0 || !strings.Contains(a.Refused, "no [[daemon.caretaker]]") {
				t.Errorf("%s: launched %d, refused %q", name, r.launched, a.Refused)
			}
			continue
		}
		if r.launched != 1 || arg(r.argv, "--branch") != "master" {
			t.Errorf("%s: launched %d on %q, refused %q", name, r.launched, arg(r.argv, "--branch"), a.Refused)
		}
	}
}

// Claim: the box's caps, the job's record folder and its filled commands are the only ones in the session file: the decoder takes
// Model_Cap_USD for model_cap_usd, so another spelling in the project's settings would win or lose by chance.
func TestNoOtherSpellingOfTheJobsKeysReachesTheSessionFile(t *testing.T) {
	r := newRig(t)
	r.env["POD_CAP"], r.env["MODEL_CAP"] = "0.25", "0.75"
	text := strings.Replace(sessionSettings, "record_dir = \"records\"\n", "record_dir = \"records\"\nPod_Cap_USD = 99\nMODEL_CAP_USD = 99\nRecord_Dir = \"/elsewhere\"\n", 1)
	r.files["tools/session.toml"] = strings.Replace(text, "[limits]", "After = \"map-caretaker submit --card @CARD@\"\n[Commands]\nSecond_Prompt = \"map-caretaker invariant-prompt --card @CARD@\"\n\n[limits]", 1)
	r.opts.Trial = true
	var written map[string]any
	r.review = func(r *rig, argv []string, _ func(string)) (int, error) {
		if _, err := toml.DecodeFile(arg(argv, "--config"), &written); err != nil {
			r.t.Fatal(err)
		}
		session(r, argv, result.Result{Ran: true}, nil)
		return 0, nil
	}
	r.run()
	commands, _ := written["commands"].(map[string]any)
	got := map[string]any{}
	for _, table := range []map[string]any{written, commands} {
		for key, value := range table {
			switch strings.ToLower(key) {
			case "pod_cap_usd", "model_cap_usd", "record_dir", "after", "second_prompt":
				got[key] = value
			}
		}
	}
	want := map[string]any{"pod_cap_usd": 0.25, "model_cap_usd": 0.75, "record_dir": filepath.Join(r.dir, "map-caretaker", "run", "record"),
		"after": "map-caretaker submit --card a.md --trial", "second_prompt": "map-caretaker invariant-prompt --card a.md"}
	if !reflect.DeepEqual(got, want) || len(config.Tables(written, "commands")) != 2 || len(written["Commands"].(map[string]any)) != 0 {
		t.Errorf("the session file holds %v (and [Commands] %v), want only %v", got, written["Commands"], want)
	}
}
