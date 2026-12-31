package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

const boxName = "example-product"

// boxWorld is a product box beside a central Droplet's real broker config: the product's clone, which its set-up left
// behind its target, a pull request whose head merged the target in, and the central daemon's job caller listening.
type boxWorld struct {
	t                             *testing.T
	clone, origin, jobDir, store  string
	dumps, login, config, factory string
	cloneAt                       string // the commit the set-up left the clone at
	request                       boxjob.Request
	ends, stages                  *nats.Subscription // as the central daemon hears them
	flags                         []string
}

func newBoxWorld(t *testing.T) *boxWorld {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the product's commands in this test are shell scripts")
	}
	dir := t.TempDir()
	w := &boxWorld{t: t, jobDir: filepath.Join(dir, "job"), store: filepath.Join(dir, "store"), dumps: filepath.Join(dir, "dumps"), factory: filepath.Join(dir, "factory")}
	for _, folder := range []string{w.jobDir, w.store, w.dumps, w.factory} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitfixture.Write(t, w.factory, ".fomo.running", "v0.20261226.4\n")

	broker := filepath.Join(dir, "broker")
	if err := brokerconf.Write(broker, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}, nil, boxName); err != nil {
		t.Fatal(err)
	}
	server := pooltest.Server(t, filepath.Join(broker, brokerconf.ConfigFile))
	w.login = filepath.Join(broker, brokerconf.BoxDir, boxName, brokerconf.JobsCred)
	w.config = filepath.Join(dir, "job-runner.toml")
	gitfixture.Write(t, dir, "job-runner.toml", fmt.Sprintf("grace_seconds = 1\nlog_dir = %q\nbox = %q\n[broker]\nurl = %q\ncredentials_file = %q\n[kinds.pr-test-%s]\ncommand = [\"true\"]\ndir = %q\ntime_limit_seconds = 10\n",
		dir, boxName, server.ClientURL(), w.login, boxName, dir))
	caller, err := brokerconf.LoadCredentials(filepath.Join(broker, brokerconf.CallerCred))
	if err != nil {
		t.Fatal(err)
	}
	nc := pooltest.Connect(t, server, nats.UserInfo(caller.User, caller.Password))
	if w.ends, err = nc.SubscribeSync(jobs.EndSubject(boxName, "*")); err != nil {
		t.Fatal(err)
	}
	if w.stages, err = nc.SubscribeSync(jobs.StageSubject(boxName, "*")); err != nil || nc.Flush() != nil {
		t.Fatal(err)
	}

	gitfixture.Write(t, dir, "deploy", "KEY")
	sum := sha256.Sum256([]byte("KEY"))
	gitfixture.Write(t, dir, "proof", hex.EncodeToString(sum[:])+"\n")
	dump := func(name string) string { return "env > " + filepath.Join(w.dumps, name) + "\n" }
	p := gitfixture.New(t, map[string]string{
		"factory.toml":   boxFactoryToml(filepath.Join(dir, "deploy"), filepath.Join(dir, "proof")),
		"ci/start.sh":    "echo start\n",
		"tools/scope.sh": dump("scope") + `echo '{"key":"full","tests":[],"uncovered":"","static":true}'` + "\n",
		"tools/prose.sh": dump("prose_only"),
		"app/x.txt":      "x\n",
	}, nil)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	commit := func(files map[string]string) string {
		for name, text := range files {
			gitfixture.Write(t, p.Main, name, text)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "c")
		return git("rev-parse", "HEAD")
	}
	w.cloneAt, w.origin, w.clone = git("rev-parse", "HEAD"), p.Origin, filepath.Join(dir, "product")
	gitfixture.Git(t, dir, "clone", "-q", p.Origin, w.clone)
	git("checkout", "-q", "-b", "wip/plan-x")
	parent := commit(map[string]string{"app/x.txt": "changed\n"})
	git("checkout", "-q", "main")
	// The target moved on: these commands are not in the clone until it follows.
	base := commit(map[string]string{"docs/a.md": "prose\n", "tools/before.sh": dump("before_pod") + "echo no card today\nexit 1\n", "tools/check.sh": dump("check") + "echo '{}'\n"})
	git("push", "-q", "origin", "main")
	git("checkout", "-q", "wip/plan-x")
	git("merge", "-q", "--no-ff", "-m", "merge main", "main")
	git("push", "-q", "origin", "wip/plan-x")
	head := git("rev-parse", "HEAD")

	w.request = boxjob.Request{
		Request: landing.Request{Job: "pr-test-" + head + "-1", Try: 1, Head: head, Base: base, Branch: "wip/plan-x", PR: 7, Plan: "plan-x", Target: "main"},
		Release: "v0.20261226.4", Started: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC), Parent: parent, ParentPassed: w.cloneAt,
	}
	cistore := filepath.Join(dir, "cistore")
	gitfixture.Write(t, dir, "cistore", "#!/bin/sh\ncmd=$1; shift\ncase $cmd in\n  token) while [ $# -gt 0 ]; do [ \"$1\" = --out ] && out=$2; shift; done; echo '{}' > \"$out\" ;;\n"+
		"  put-dir) mkdir -p "+w.store+"/$1 && cp \"$2\"/* "+w.store+"/$1/ ;;\n  *) exit 1 ;;\nesac\n")
	if err := os.Chmod(cistore, 0o755); err != nil {
		t.Fatal(err)
	}
	w.flags = []string{"--dir", w.jobDir, "--target", "main", "--release", w.clone, "--box-jobs", w.config, "--factory", w.factory,
		"--pool-config", filepath.Join(dir, "creds", "pool.toml"), "--pod-key", filepath.Join(dir, "creds", "agent_ssh_key"),
		"--cistore", cistore, "--cistore-config", filepath.Join(broker, "cistore.toml")}
	return w
}

func boxFactoryToml(key, proof string) string {
	return fmt.Sprintf(`[landing]
start_script = "ci/start.sh"
scope_command = ["sh", "tools/scope.sh"]
scope_user = "no-such-scope-user"
floor_paths = []
floor_tests = []
card_paths = ["docs/map/*.md"]
deploy_key = %q
deploy_key_proof = %q
bot_login = "the-bot[bot]"
bot_name = "The Bot"
bot_email = "bot@example.invalid"
spend_key = "MAX_SPEND_USD"
spend_default = 0.67
spend_ceiling = 2.0
suite_spend = 0.5
cards = ["Card A"]
prose_only = ["sh", "tools/prose.sh"]
before_pod = ["sh", "tools/before.sh"]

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

[daemon]
owner = "o"
accept_label = "a"
result_marker = "r"
review_marker = "v"
head_result_marker = "h"
session_bot = "b"

[[daemon.check]]
name = "downloads"
command = ["sh", "tools/check.sh"]
labels = []
priority = "low"
`, key, proof)
}

// run is `landing` with the box's flags and more.
func (w *boxWorld) run(command string, more ...string) (int, string) {
	var out, errs bytes.Buffer
	code := run(append(append([]string{command}, w.flags...), more...), &out, &errs, noEnv)
	return code, out.String() + errs.String()
}

// end is the next end message the central daemon hears, of the test's job.
func (w *boxWorld) end() boxjob.End { return w.endOf(w.request.Job) }

func (w *boxWorld) endOf(job string) boxjob.End {
	w.t.Helper()
	msg, err := w.ends.NextMsg(5 * time.Second)
	if err != nil {
		w.t.Fatal("no end was heard: ", err)
	}
	end, err := boxjob.DecodeEnd(msg.Data, job)
	if err != nil || msg.Subject != jobs.EndSubject(boxName, job) {
		w.t.Fatalf("%s on %s: %v", msg.Data, msg.Subject, err)
	}
	return end
}

func (w *boxWorld) head() string { return gitfixture.Git(w.t, w.clone, "rev-parse", "HEAD") }

// A test on a product box brings the clone to the request's base before it runs anything from it, gives no product
// command a login, and sends the result of a run that never started, keeping it in the run's folder of the log store
// too. A scheduled check's command gets no login either.
func TestATestOnAProductBoxAnswersTheCentralDaemonAndGivesItsProductNoLogin(t *testing.T) {
	w := newBoxWorld(t)
	t.Setenv("LANDING_CREDENTIALS", w.login)
	t.Setenv("BROKER_LOGIN", w.login) // whatever its name
	t.Setenv("KEPT", "kept")

	code, said := w.run("test", w.request.Args()...)
	if code != landing.ExitStopped || w.head() != w.request.Base {
		t.Fatalf("exit %d, the clone at %s:\n%s", code, w.head(), said)
	}
	end := w.end()
	var result landing.Document
	if err := json.Unmarshal(end.Result, &result); err != nil || end.Wait != "" || end.RunID != w.request.RunID() {
		t.Fatalf("%+v: %v", end, err)
	}
	if result.Outcome != "stopped" || result.Message != "no card today" || result.RunID != nil {
		t.Errorf("result %+v\n%s", result, said)
	}
	var record, sent bytes.Buffer
	data, err := os.ReadFile(filepath.Join(w.store, "ci-logs", "runs", end.RunID, "record.json"))
	if err != nil || json.Compact(&record, data) != nil || json.Compact(&sent, end.Result) != nil || record.String() != sent.String() {
		t.Errorf("the record (%v):\n%s\nthe result sent:\n%s", err, data, end.Result)
	}
	if left, _ := os.ReadDir(w.jobDir); len(left) != 1 { // the job's clone, and no request, result or token
		t.Errorf("the job's folder holds %v", left)
	}

	// The scheduled jobs answer the same way: the job.json they leave is kept in the job's own folder and the end is said.
	logStore := w.flags[len(w.flags)-4:] // --cistore and --cistore-config
	// A check's folder is cleared when it starts, and its name is the product's: a folder of the box's own that has the
	// same name is out of its reach.
	gitfixture.Write(t, w.jobDir, "downloads/kept", "the box's own\n")
	for job, command := range map[string][]string{
		"full-suite-example-product-20261226": append([]string{"suite"}, w.flags...),
		"check-downloads-example-product-20261226": append([]string{"scheduled-check", "downloads", "--dir", w.jobDir, "--release", w.clone,
			"--target", "main", "--box-jobs", w.config, "--factory", w.factory}, logStore...),
	} {
		var out, errs bytes.Buffer
		if code := run(append(command, boxjob.Scheduled{Job: job, Release: w.request.Release}.Args()...), &out, &errs, noEnv); code != 0 {
			t.Fatalf("%s: %d %s%s", job, code, out.String(), errs.String())
		}
		left := filepath.Join(w.jobDir, "full-suite", "job.json")
		if command[0] == "scheduled-check" {
			left = filepath.Join(w.jobDir, "scheduled-checks", "downloads", "job.json")
		}
		kept, err := os.ReadFile(filepath.Join(w.store, "ci-logs", "runs", job, "answer.json"))
		if wrote, _ := os.ReadFile(left); err != nil || len(wrote) == 0 || !bytes.Equal(kept, wrote) {
			t.Errorf("%s: the answer kept (%v):\n%s\nthe one left:\n%s", job, err, kept, wrote)
		}
		if end := w.endOf(job); end.Wait != "" || end.Result != nil {
			t.Errorf("%s: %+v", job, end)
		}
		out.Reset()
		code := run(append(command, boxjob.Scheduled{Job: job, Release: "v0.20261227.1"}.Args()...), &out, &errs, noEnv)
		if end := w.endOf(job); code != boxjob.ExitWait || end.Wait != boxjob.OtherRelease {
			t.Errorf("%s of another release: %d %+v", job, code, end)
		}
	}
	fullRun(t, w)
	if _, err := os.Stat(filepath.Join(w.jobDir, "downloads", "kept")); err != nil {
		t.Errorf("the check's run reached a folder of the box's own: %v", err)
	}
	for _, command := range []string{"scope", "prose_only", "before_pod", "check"} {
		env, err := os.ReadFile(filepath.Join(w.dumps, command))
		if err != nil || !strings.Contains(string(env), "PATH=") {
			t.Errorf("%s did not run: %v", command, err)
			continue
		}
		if strings.Contains(string(env), filepath.Dir(w.login)) || strings.Contains(string(env), "LANDING_CREDENTIALS") {
			t.Errorf("%s was given a login:\n%s", command, env)
		}
		if command != "scope" && !strings.Contains(string(env), "KEPT=kept") {
			t.Errorf("%s lost a setting of the box", command)
		}
	}
}

// fullRun asks the box for full runs of the commit its clone is at. One has a clone and an answer of its own, apart from
// the scheduled suite's, the answer names its job, and no other job runs beside it. One whose answer cannot be written
// publishes none, so an older answer is never taken for it.
func fullRun(t *testing.T, w *boxWorld) {
	t.Helper()
	wait := cloneWait
	cloneWait = 0
	t.Cleanup(func() { cloneWait = wait })
	ask := func(job string) (int, string) {
		var out, errs bytes.Buffer
		asked := boxjob.Scheduled{Job: job, Release: w.request.Release, Head: w.cloneAt}
		code := run(append(append([]string{"suite"}, w.flags...), asked.Args()...), &out, &errs, noEnv)
		return code, out.String() + errs.String()
	}
	kept := func(job string) (string, error) {
		data, err := os.ReadFile(filepath.Join(w.store, "ci-logs", "runs", job, "answer.json"))
		return string(data), err
	}
	beside, err := landing.HoldClone(context.Background(), landing.ExecGit, w.clone, "main", "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	code, said := ask("full-run-1")
	if end := w.endOf("full-run-1"); code != boxjob.ExitWait || end.Wait != boxjob.CloneBusy {
		t.Fatalf("a full run beside another job: %d %+v %s", code, end, said)
	}
	beside()
	if code, said = ask("full-run-2"); code != 0 {
		t.Fatalf("full run: %d %s", code, said)
	}
	w.endOf("full-run-2")
	if answer, err := kept("full-run-2"); err != nil || !strings.Contains(answer, `"job": "full-run-2"`) {
		t.Errorf("the full run's answer: %v\n%s", err, answer)
	}
	folder := filepath.Join(w.jobDir, "full-run", "full-suite")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o755) })
	if os.Geteuid() == 0 {
		return // root writes it all the same
	}
	if code, said = ask("full-run-3"); code != landing.ExitStopped {
		t.Errorf("an answer that cannot be written: %d %s", code, said)
	}
	w.endOf("full-run-3")
	if answer, err := kept("full-run-3"); err == nil {
		t.Errorf("an older answer was published:\n%s", answer)
	}
}

// A request of another Factory release or another version is a wait: nothing runs, the clone does not move, and the end
// says the fixed word. The box's job login may publish the stages it sends.
func TestARequestOfAnotherReleaseOrVersionIsWaitedOn(t *testing.T) {
	w := newBoxWorld(t)
	other := w.request
	other.Release = "v0.20261227.1"
	later := append(w.request.Args()[1:], "--request-version=2", "--request-new-field=1")
	for name, args := range map[string][]string{"release": other.Args(), "version": later} {
		code, said := w.run("test", args...)
		if code != boxjob.ExitWait || w.head() != w.cloneAt {
			t.Fatalf("%s: exit %d, the clone at %s:\n%s", name, code, w.head(), said)
		}
		if end := w.end(); end.Wait != boxjob.OtherRelease || end.Result != nil {
			t.Errorf("%s: %+v", name, end)
		}
	}
	if left, _ := os.ReadDir(w.store); len(left) != 0 {
		t.Errorf("a record was kept: %v", left)
	}
	box, err := openProductBox(options{boxJobs: w.config, factory: w.factory})
	if err != nil {
		t.Fatal(err)
	}
	line := box.line(w.request.Job, func(said string) { t.Error(said) })
	defer line.nc.Close()
	line.stages()(landing.StageRenting, -1, false)
	msg, err := w.stages.NextMsg(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := boxjob.DecodeStage(msg.Data, w.request.Job); err != nil || got.Stage != landing.StageRenting {
		t.Errorf("%s: %v", msg.Data, err)
	}
}

// A product box reads a pod with the pod-check its own Factory release pins: the product's script places no Factory
// package in its clone, so a run there must not look for the pin in it.
func TestAProductBoxReadsAPodWithItsOwnFactoryReleasesPodCheck(t *testing.T) {
	w := newBoxWorld(t)
	sum := strings.Repeat("ab", 32)
	gitfixture.Write(t, w.factory, ".fomo/skills/efiongs-fomo-map/scripts/tools-manifest.json",
		`{"suite": "v0.20990101.0", "tools": {"pod-check": {"version": "1", "files": {"linux-amd64": {"name": "pod-check-linux-amd64", "sha256": "`+sum+`"}}}}}`)
	o := options{release: w.clone, dir: w.jobDir, boxJobs: w.config, factory: w.factory}
	box, err := openProductBox(o)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"test", "suite"} {
		job, err := newJob(o, func(string) {}, box)
		if err != nil {
			t.Fatal(err)
		}
		if reading, err := job.Env.Reading(); err != nil || !strings.Contains(reading, "/download/v0.20990101.0/pod-check-linux-amd64") || !strings.Contains(reading, sum) {
			t.Errorf("%s reads a pod with %q, %v", command, reading, err)
		}
	}
}

// The two settings a product's factory.toml names reach the job on its box, though their names begin as a login's do.
func TestAProductBoxsJobReadsTheSettingsItsProductNames(t *testing.T) {
	env := landing.NewEnv(landing.Settings{SpendKey: "LANDING_MAX_SPEND_USD", ReadyKey: "LANDING_READY_LIMIT_S"}, ".", ".", nil, func(string) {})
	env.Environ = []string{"HOME=/srv/factory", "LANDING_MAX_SPEND_USD=1.5", "LANDING_POOL_CONFIG=/etc/pool.toml", "LANDING_READY_LIMIT_S=600"}
	(&productBox{}).apply(&env, &landing.Rental{}, options{release: "."})
	slices.Sort(env.Environ)
	if want := []string{"HOME=/srv/factory", "LANDING_MAX_SPEND_USD=1.5", "LANDING_READY_LIMIT_S=600"}; !slices.Equal(env.Environ, want) {
		t.Errorf("the job's environment: %q", env.Environ)
	}
}
