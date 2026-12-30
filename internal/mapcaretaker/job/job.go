// Package job is the map caretaker's job on the box: the program the job service starts for each audit. It reads the keys from the
// box's secrets file by path, refuses at no cost when one is missing or the settings are not safe, fetches the target's head, fills
// the session settings, starts `review session` once for the card it was given, and leaves its answer where the schedule reads it.
// No key is on a command line: the session gets them in its environment and uploads them to the pod as files, and every line the
// session prints is scrubbed here again.
package job

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/harness"
	"github.com/efi0ng/efiongs-fomo/internal/review/publish"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// The variables the session's `[[secret_files]]` read: the session settings upload them to the pod for the submit.
const (
	AppKeyEnv   = "MAP_CARETAKER_APP_KEY"
	ClientIDEnv = "MAP_CARETAKER_CLIENT_ID"
)

// CardMark stands for the card's file name in the session settings' second_prompt and after commands, which the review gives no argument but
// the after command's: the job writes the card in, having held it to a plain file name.
const CardMark = "@CARD@"

// Plan is the name the pod's record gives the audit's session.
const Plan = "map-caretaker"

// Names are the names of the secrets in the box's secrets file; no value is ever here.
type Names struct {
	ClientID string // the App's client id
	KeyFile  string // the path of the App's key file
	ModelKey string // the model's paid key: optional, a fallback when the subscription is unavailable
}

// Options are what the job is told, all paths and names.
type Options struct {
	Dir         string // the daemon's folder: the answer is <Dir>/map-caretaker/job.json
	RunID, Card string // the schedule's two arguments
	// Project is a copy of the repository whose factory.toml names the branch audited, which the session's base_branch
	// must name too, and the settings file. It is read and nothing in it runs.
	Project     string
	Repo        string // where the box clones the project from
	Session     string // the review session settings, in the repository at the target's head
	SecretsFile string
	Names       Names
	PodCapEnv   string // optional: the setting holding the pod's cap, at most the session settings' own
	ModelCapEnv string // optional: the same for the model
	Review      string // the review program
	PoolLogin   string
	DeployKey   string // the file of the repository's deploy key
	ReleaseFrom string // the daemon's release checkout: its noted Factory release is handed on to the review pod; "" hands none on
	Program     string // the audit tool as the pod runs it, for the pass's own prompt
	Dropped     int    // optional: the number of a dropped caretaker pull request this run starts from, 0 for none
	Trial       bool   // the submit commits in the pod and pushes and opens nothing
}

// Deps are the seams of the job: nothing here touches the network or a pod except through them.
type Deps struct {
	Getenv  func(string) string
	Environ func() []string
	Now     func() time.Time
	// Git runs git in dir with the extra environment and gives its output.
	Git func(ctx context.Context, dir string, env []string, args ...string) (string, error)
	// Launch runs a program in dir with the environment, writing what it prints to out, and gives its exit status.
	Launch func(ctx context.Context, dir string, argv, env []string, out func(line string)) (int, error)
	// Pull reads a pull request through GitHub's API; nil is ReadPull.
	Pull PullReader
	Say  func(string)
}

// outputTail is how much of what the session printed a failure keeps.
const outputTail = 600

// Run does the job and leaves its answer; the answer is also returned. An error means the answer could not be written.
func Run(ctx context.Context, o Options, d Deps) (audit.Answer, error) {
	folder := filepath.Join(o.Dir, landing.AuditFolder)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		return audit.Answer{}, err
	}
	_ = os.Remove(filepath.Join(folder, audit.AnswerName)) // an earlier run's answer is never this run's
	a := audit.Answer{Started: d.Now().UTC().Format(time.RFC3339Nano), Card: o.Card}
	if d.Pull == nil {
		d.Pull = ReadPull
	}
	(&runner{o: o, d: d, folder: folder}).run(ctx, &a)
	return a, writeAnswer(filepath.Join(folder, audit.AnswerName), a)
}

func writeAnswer(file string, a audit.Answer) error {
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

type runner struct {
	cfg     config.Config // the session settings at the target's head
	o       Options
	d       Deps
	folder  string
	secrets []string // every secret text, to scrub from what is said and kept
	// What the project's copy names: the branch audited, and the settings file in the repository at its head.
	target, settings string
}

// refuse is an answer that cost nothing: nothing was leased.
func (r *runner) refuse(a *audit.Answer, format string, args ...any) {
	a.Refused = r.clean(fmt.Sprintf(format, args...))
}

func (r *runner) clean(text string) string { return scrub.Text(text, r.secrets...) }

func (r *runner) run(ctx context.Context, a *audit.Answer) {
	o := r.o
	if !mapcaretaker.ValidRunID(o.RunID) || !mapcaretaker.ValidCard(o.Card) {
		r.refuse(a, "the run id or the card is not one the schedule gives")
		return
	}
	keys, why := r.readKeys()
	if why != "" {
		r.refuse(a, "%s", why)
		return
	}
	if why := r.fromProject(); why != "" {
		r.refuse(a, "%s", why)
		return
	}
	clone := filepath.Join(r.folder, "clone")
	head, err := r.fetch(ctx, clone)
	if err != nil {
		r.refuse(a, "the head of %s could not be fetched: %v", r.target, err)
		return
	}
	settings, cfg, why := r.load(clone)
	r.cfg = cfg
	if why != "" {
		r.refuse(a, "%s", why)
		return
	}
	pod, model, why := r.caps(cfg)
	if why != "" {
		r.refuse(a, "%s", why)
		return
	}
	run := filepath.Join(r.folder, "run")
	if err := os.RemoveAll(run); err != nil {
		r.refuse(a, "the run's folder could not be cleared: %v", err)
		return
	}
	files, err := r.prepare(run, clone, settings, cfg.Commands, pod, model, r.dropped(ctx, clone, settings, keys))
	if err != nil {
		r.refuse(a, "%v", err)
		return
	}
	r.session(ctx, a, clone, head, files, keys)
}

// fromProject takes the target and the audit's settings file from the project's copy.
func (r *runner) fromProject() string {
	facts, err := queue.LoadCaretakerFacts(r.o.Project)
	switch {
	case err != nil:
		return "the project's copy cannot be read: " + err.Error()
	case facts.Audit == nil:
		return "the project's factory.toml has no [[daemon.caretaker]]"
	case !filepath.IsLocal(filepath.FromSlash(facts.Audit.Settings)):
		return "the project's [[daemon.caretaker]] settings is not a path inside the project"
	}
	r.target, r.settings = facts.Target, facts.Audit.Settings
	return ""
}

// readKeys reads the secrets the audit needs from the box's secrets file; each missing one is named, none is shown.
func (r *runner) readKeys() (keys, string) {
	o := r.o
	text, err := os.ReadFile(o.SecretsFile)
	if err != nil {
		return keys{}, "the box's secrets file cannot be read: " + err.Error()
	}
	pairs, err := secretfile.Parse(string(text), filepath.Base(o.SecretsFile))
	if err != nil {
		return keys{}, err.Error()
	}
	var missing []string
	k := keys{clientID: strings.TrimSpace(pairs[o.Names.ClientID])}
	if k.clientID == "" {
		missing = append(missing, o.Names.ClientID+" is not in the secrets file")
	}
	if o.Names.ModelKey != "" {
		if k.model = strings.TrimSpace(pairs[o.Names.ModelKey]); k.model == "" {
			missing = append(missing, o.Names.ModelKey+" is not in the secrets file")
		}
	}
	switch file := strings.TrimSpace(pairs[o.Names.KeyFile]); {
	case file == "":
		missing = append(missing, o.Names.KeyFile+" is not in the secrets file")
	default:
		pem, err := os.ReadFile(file)
		if err != nil || strings.TrimSpace(string(pem)) == "" {
			missing = append(missing, o.Names.KeyFile+" names a key file that is missing or empty")
		} else {
			k.appKey, k.keyFile = strings.TrimSpace(string(pem)), file
		}
	}
	r.secrets = []string{k.clientID, k.model, k.appKey}
	if o.DeployKey != "" {
		if data, err := os.ReadFile(o.DeployKey); err == nil {
			r.secrets = append(r.secrets, string(data))
		}
	}
	if len(missing) > 0 {
		return keys{}, strings.Join(missing, "; ")
	}
	return k, ""
}

type keys struct{ clientID, model, appKey, keyFile string }

var httpsRepo = regexp.MustCompile(`^https://`)

// gitEnv is the environment of a git command that reaches the repository: an ssh repository with the deploy key's file.
func (r *runner) gitEnv() []string {
	if httpsRepo.MatchString(r.o.Repo) || r.o.DeployKey == "" {
		return nil
	}
	return []string{"GIT_SSH_COMMAND=" + publish.SSHCommand(r.o.DeployKey)}
}

// fetch makes a clone of the target's head, in a folder of the job's own, and gives the head's commit.
func (r *runner) fetch(ctx context.Context, clone string) (string, error) {
	if err := os.RemoveAll(clone); err != nil {
		return "", err
	}
	if err := os.MkdirAll(clone, 0o750); err != nil {
		return "", err
	}
	ref := "refs/remotes/origin/" + r.target
	// As the set-up's clones: a tracked symlink is a plain file, never a way to one of the box's.
	steps := [][]string{{"init", "-q"}, {"config", "core.symlinks", "false"}, {"remote", "add", "origin", r.o.Repo},
		{"fetch", "-q", "--depth", "1", "origin", "+refs/heads/" + r.target + ":" + ref}}
	for _, args := range steps {
		if _, err := r.d.Git(ctx, clone, r.gitEnv(), args...); err != nil {
			return "", fmt.Errorf("git %s: %w", args[0], err)
		}
	}
	head, err := r.d.Git(ctx, clone, nil, "rev-parse", ref)
	if err != nil {
		return "", err
	}
	head = strings.TrimSpace(head)
	if _, err := r.d.Git(ctx, clone, nil, "checkout", "-q", "--detach", head); err != nil {
		return "", err
	}
	return head, nil
}

// load reads the two settings files at the target's head and refuses what would leave the audit unsafe or unable to finish.
func (r *runner) load(clone string) (mapcaretaker.Settings, config.Config, string) {
	o := r.o
	settings, err := mapcaretaker.LoadSettings(filepath.Join(clone, filepath.FromSlash(r.settings)))
	if err != nil {
		return settings, config.Config{}, err.Error()
	}
	switch {
	case len(settings.Protected) == 0:
		return settings, config.Config{}, "the map caretaker settings protect no card (protected is empty): no card may be open to edits"
	case settings.IsProtected(o.Card):
		return settings, config.Config{}, o.Card + " is protected: the audit never takes it"
	}
	if _, err := os.Stat(filepath.Join(clone, filepath.FromSlash(settings.CardPath(o.Card)))); err != nil {
		return settings, config.Config{}, o.Card + " is not a card at the target's head"
	}
	cfg, err := config.LoadSession(filepath.Join(clone, filepath.FromSlash(o.Session)))
	if err != nil {
		return settings, cfg, err.Error()
	}
	have := map[string]bool{}
	for _, f := range cfg.SecretFiles {
		have[f.Env] = true
	}
	switch {
	case cfg.BaseBranch != r.target:
		return settings, cfg, fmt.Sprintf("the session settings' base_branch is %q, not the target %q", cfg.BaseBranch, r.target)
	case !have[AppKeyEnv] || !have[ClientIDEnv]:
		return settings, cfg, fmt.Sprintf("the session settings upload no [[secret_files]] for %s and %s: the pod could not publish", AppKeyEnv, ClientIDEnv)
	case !strings.Contains(cfg.Commands.After, CardMark) || !strings.Contains(cfg.Commands.SecondPrompt, CardMark):
		return settings, cfg, "the session settings' after and second_prompt commands do not name the card (" + CardMark + "), and the audit is two passes: both are needed"
	case !strings.Contains(cfg.Commands.Run, "REVIEW_PASS_DIR"):
		return settings, cfg, "the session settings' run command does not keep OpenCode's data under $REVIEW_PASS_DIR/data, so the audit's spend could not be read in full"
	case cfg.WorkUser == "":
		return settings, cfg, "the session settings name no work_user: the model's work and the submit would run as the pod login, which holds the pod's keys"
	case cfg.Model == "":
		return settings, cfg, "the session settings name no model: the audit runs the model the project approved"
	case cfg.HarnessName() != harness.OpenCode:
		return settings, cfg, "the session settings do not name the " + harness.OpenCode + " harness"
	}
	return settings, cfg, ""
}

// caps are the dollars this run may spend: the setting the box holds, else the session settings' own. A value that is not a
// number above 0 and at most the session settings' own is refused, never replaced by the default.
func (r *runner) caps(cfg config.Config) (pod, model float64, why string) {
	take := func(env string, ceiling float64) (float64, string) {
		value := ""
		if env != "" {
			value = strings.TrimSpace(r.d.Getenv(env))
		}
		if value == "" {
			return ceiling, ""
		}
		v, err := strconv.ParseFloat(value, 64)
		if err != nil || !(v > 0) || v > ceiling { // !(v > 0) also refuses NaN
			return 0, fmt.Sprintf("%s is not a dollar amount above 0 and at most the session settings' %.2f", env, ceiling)
		}
		return v, ""
	}
	pod, why = take(r.o.PodCapEnv, cfg.PodCapUSD)
	if why != "" {
		return 0, 0, why
	}
	model, why = take(r.o.ModelCapEnv, cfg.ModelCapUSD)
	return pod, model, why
}

// runFiles are the files of one run.
type runFiles struct{ dir, session, prompt, result, heartbeat, log, record string }

// prepare writes the filled session settings and the first pass's prompt.
func (r *runner) prepare(run, clone string, settings mapcaretaker.Settings, approved config.Commands, pod, model float64, from *mapcaretaker.Dropped) (runFiles, error) {
	f := runFiles{dir: run, session: filepath.Join(run, "session.toml"), prompt: filepath.Join(run, "prompt.md"), result: filepath.Join(run, "result.json"),
		heartbeat: filepath.Join(run, "heartbeat.json"), log: filepath.Join(run, "tool-output.log"), record: filepath.Join(run, "record")}
	if err := os.MkdirAll(f.record, 0o750); err != nil {
		return f, err
	}
	var doc map[string]any
	if _, err := toml.DecodeFile(filepath.Join(clone, filepath.FromSlash(r.o.Session)), &doc); err != nil {
		return f, err
	}
	// The job's own keys are the only ones: another spelling of one in the project's file would win or lose by chance.
	config.DropKeys(doc, "pod_cap_usd", "model_cap_usd", "record_dir")
	doc["pod_cap_usd"], doc["model_cap_usd"], doc["record_dir"] = pod, model, f.record
	for _, table := range config.Tables(doc, "commands") {
		config.DropKeys(table, "after", "second_prompt")
	}
	commands, ok := doc["commands"].(map[string]any)
	if !ok {
		commands = map[string]any{}
		doc["commands"] = commands
	}
	after := strings.ReplaceAll(approved.After, CardMark, r.o.Card)
	if r.o.Trial {
		after += " --trial"
	}
	commands["after"], commands["second_prompt"] = after, strings.ReplaceAll(approved.SecondPrompt, CardMark, r.o.Card)
	var text strings.Builder
	if err := toml.NewEncoder(&text).Encode(doc); err != nil {
		return f, err
	}
	if err := os.WriteFile(f.session, []byte(text.String()), 0o600); err != nil {
		return f, err
	}
	if _, err := config.LoadSession(f.session); err != nil {
		return f, fmt.Errorf("the filled session settings are refused: %w", err)
	}
	accept := fmt.Sprintf("%s accept --settings %s --card %s --report - <<'REPORT'", r.o.Program, r.settings, r.o.Card)
	// The box holds every key, so nothing of the project runs here: the card is not counted, the pod runs the command.
	prompt, err := mapcaretaker.MapPromptUncounted(clone, settings, r.o.Card, accept, from)
	if err != nil {
		return f, fmt.Errorf("the first pass's prompt: %w", err)
	}
	return f, os.WriteFile(f.prompt, []byte(prompt), 0o600)
}

// session starts `review session` and turns what it leaves into the answer.
func (r *runner) session(ctx context.Context, a *audit.Answer, clone, head string, f runFiles, k keys) {
	o := r.o
	argv := []string{o.Review, "session", "--config", f.session, "--plan", Plan, "--branch", r.target, "--head", head, "--prompt", f.prompt,
		"--result", f.result, "--heartbeat", f.heartbeat, "--asked-by", "schedule", "--asked-for", Plan + " " + o.RunID,
		"--pool-login", o.PoolLogin,
		"--settings-from", f.dir} // else the clone's `.env`, the project's, could name files of the box's for the session to read
	if o.DeployKey != "" {
		argv = append(argv, "--deploy-key-file", o.DeployKey)
	}
	if pkg := (landing.Env{Release: o.ReleaseFrom}).DaemonPackage(); o.ReleaseFrom != "" && pkg != "" { // the daemon's running release: the pod is made to take it, as `review answer`'s pods are
		argv = append(argv, "--host-package", pkg)
	}
	env := append(r.d.Environ(), AppKeyEnv+"="+k.appKey, ClientIDEnv+"="+k.clientID)
	if k.model != "" {
		env = append(env, r.cfg.ModelKeyEnv+"="+k.model)
	}
	log, err := os.OpenFile(f.log, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		r.refuse(a, "the tool's log cannot be written: %v", err)
		return
	}
	defer log.Close()
	var tail strings.Builder
	say := func(line string) {
		line = r.clean(line)
		fmt.Fprintln(log, line)
		tail.WriteString(line + "\n")
		if tail.Len() > 4*outputTail {
			s := tail.String()
			tail.Reset()
			tail.WriteString(s[len(s)-2*outputTail:])
		}
		r.d.Say(line)
	}
	code, err := r.d.Launch(ctx, clone, argv, env, say)
	out := strings.TrimSpace(tail.String())
	res, haveResult := r.readSession(f.result)
	switch {
	case !haveResult:
		r.noResult(a, code, err, out)
	case !res.Ran:
		a.CostUSD = cost(res)
		a.Cause = r.clean("the session did not run: " + res.NotRun)
	default:
		a.CostUSD = cost(res)
		r.answer(a, f, res)
	}
}

// readSession is the session's result file, when it left one.
func (r *runner) readSession(file string) (result.Result, bool) {
	var res result.Result
	data, err := os.ReadFile(file)
	return res, err == nil && json.Unmarshal(data, &res) == nil
}

// cost is what the session cost in dollars: the pod's, and the model's only when it was paid for (a subscription's figure is an estimate).
func cost(res result.Result) *float64 {
	total := res.Cost.ChargedUSD + paidModelUSD(res)
	return &total
}

func paidModelUSD(res result.Result) float64 {
	if res.ModelRoute == "paid" {
		return res.Cost.ModelUSD
	}
	return 0
}

// noResult is a session that left no result: when it was turned away before any lease nothing was paid; any other end may have paid for a pod, and no cost is claimed.
func (r *runner) noResult(a *audit.Answer, code int, err error, out string) {
	reason := lastReason(out)
	switch {
	case err == nil && code == 3 && strings.Contains(reason, "no pod"):
		a.NoPod = reason
	case err == nil && (code == 3 || code == 2):
		r.refuse(a, "%s", orText(reason, fmt.Sprintf("the session was refused (exit %d)", code)))
	case err != nil:
		a.Cause = r.clean(fmt.Sprintf("the session could not be run or was stopped (%v): a pod may have been paid for", err))
	default:
		a.Cause = r.clean(fmt.Sprintf("the session ended (exit %d) with no result: a pod may have been paid for. %s", code, tailOf(out)))
	}
}

func orText(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// lastReason is the last line the session said that names why it did not go ahead.
func lastReason(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.Contains(l, "no pod") || strings.HasPrefix(l, "review: not run (") || strings.HasPrefix(l, "review: refused") {
			return l
		}
	}
	return ""
}

func tailOf(out string) string {
	if len(out) > outputTail {
		out = out[len(out)-outputTail:]
	}
	return strings.Join(strings.Fields(out), " ")
}

// answer reads the audit's own result out of the record the session brought back.
func (r *runner) answer(a *audit.Answer, f runFiles, res result.Result) {
	record := res.Record
	if rel, err := filepath.Rel(f.record, record); err != nil || strings.HasPrefix(rel, "..") {
		a.Cause = "the session's record is not in the run's folder"
		return
	}
	got, err := mapcaretaker.ReadResult(filepath.Join(record, "map-caretaker-result.json"))
	if err != nil {
		a.Cause = r.clean("the session ran and left no readable result of the audit: " + r.afterNote(res))
		return
	}
	got.Harness, got.Model, got.ModelUSD = res.Harness, res.Model, paidModelUSD(res)
	a.Result = &got
}

// afterNote says what the after command did, from the session's own result.
func (r *runner) afterNote(res result.Result) string {
	s := res.Session
	switch {
	case s == nil:
		return "the session says nothing of its after command"
	case !s.AfterRan:
		return "the after command did not run (" + orText(res.NotRun, orText(s.AfterNote, "the pass did not end on its own")) + ")"
	}
	return fmt.Sprintf("the after command exited %d. %s", s.AfterExit, tailOf(s.AfterOutput))
}

// Summary is the one line the job prints when it ends: how it ended, never a key.
func Summary(a audit.Answer) string {
	switch {
	case a.NoPod != "":
		return "map caretaker job: no pod: " + a.NoPod
	case a.Refused != "":
		return "map caretaker job: refused, nothing paid: " + a.Refused
	case a.Result == nil:
		return "map caretaker job: no result: " + a.Cause
	}
	return "map caretaker job: " + a.Result.Status
}
