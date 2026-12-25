package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/harness"
	"github.com/efi0ng/efiongs-fomo/internal/review/preflight"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/publish"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
	"github.com/nats-io/nats.go"
)

// runCommand reviews a branch's pushed head on a leased pod. The exit status is run's: 0 ran, 1 not run, 3 refused (the pool said there is no pod).
func runCommand(args []string, out, errs io.Writer) (int, error) {
	var q request
	if err := parse("run", args, errs, func(f *flag.FlagSet) {
		q.commonFlags(f)
		f.StringVar(&q.prompt, "prompt", "", "the review prompt")
		f.StringVar(&q.triagePrompt, "triage-prompt", "", "the triage prompt")
		f.IntVar(&q.pr, "pr", 0, "optional: the pull request to guard and comment on (needs [github] in the config): a head with a marker there is not run again, and a run that leased a pod leaves its cost marker")
	}, "config", "plan", "branch", "head", "prompt", "triage-prompt", "result"); err != nil {
		return 0, err
	}
	return launch(q, errs)
}

// sessionCommand runs one headless pass on a branch's pushed head on a leased pod, then the project's after command.
// The exit status is run's.
func sessionCommand(args []string, out, errs io.Writer) (int, error) {
	q := request{session: true}
	if err := parse("session", args, errs, func(f *flag.FlagSet) {
		q.commonFlags(f)
		f.StringVar(&q.prompt, "prompt", "", "the pass's prompt")
		f.Func("after-arg", "an argument for the after command ($1, $2 ...); repeat for more; never a key (it is on the pod's command line)", func(v string) error {
			q.afterArgs = append(q.afterArgs, v)
			return nil
		})
	}, "config", "plan", "branch", "head", "prompt", "result"); err != nil {
		return 0, err
	}
	return launch(q, errs)
}

// request is a review's or a session's command line.
type request struct {
	configFile, plan, branch, head, resultPath, heartbeatPath string
	prompt, triagePrompt                                      string // files
	poolLogin, settingsFrom, deployKeyFile, podTools          string
	hostPackage                                               string // the daemon's Factory release, handed on by `review answer`
	factoryFile                                               string // optional: the default branch's factory.toml, already fetched
	pr                                                        int
	trial, session                                            bool
	afterArgs                                                 []string
	origin                                                    func() (*pool.Origin, error)
}

func (q *request) commonFlags(f *flag.FlagSet) {
	f.StringVar(&q.configFile, "config", "", "the project's review file")
	f.StringVar(&q.plan, "plan", "", "the plan's name (a plain name)")
	f.StringVar(&q.branch, "branch", "", "the branch to review")
	f.StringVar(&q.head, "head", "", "the commit the branch's head must be")
	f.StringVar(&q.resultPath, "result", "", "where the result goes; a head whose result exists is not run again")
	f.StringVar(&q.heartbeatPath, "heartbeat", "", "optional: a JSON file replaced once a minute and at each stage change")
	f.BoolVar(&q.trial, "trial", false, "mark the record a trial: the rates leave it out")
	f.StringVar(&q.poolLogin, "pool-login", os.Getenv("POD_POOL_LOGIN"), "the folder with this machine's pool login (pod-pool.toml, agent.json, agent_ssh_key); default $POD_POOL_LOGIN; then the config has no [pool] or ssh_key_file")
	f.StringVar(&q.settingsFrom, "settings-from", "", "the checkout whose .env names the secrets files the model key (and deploy key) may come from; default the working repository")
	f.StringVar(&q.deployKeyFile, "deploy-key-file", "", "a file holding the deploy key of an ssh repo_url, when neither the environment nor the secrets files have it")
	f.StringVar(&q.factoryFile, "factory-file", "", "optional: the default branch's factory.toml, where the commit author and the counted logins come from when the config leaves them out; default origin/<base_branch>:factory.toml")
	f.StringVar(&q.podTools, "pod-tools", "", "a folder with a linux-amd64 build of model-use to place on the pod instead of the release's, for a build not yet released")
	f.StringVar(&q.hostPackage, "host-package", "", "the exact Factory package release (1.2.3 or v1.2.3, no range) the pod is made to take (the daemon's, which `review answer` hands on); default: the Factory's range")
	q.origin = pool.OriginFlags(f)
}

func launch(q request, errs io.Writer) (int, error) {
	// The review desk hands on the release it runs: one version, never a range.
	if req, err := agentconf.ParseRequirement(q.hostPackage); err != nil {
		return 0, usageError("--host-package " + err.Error())
	} else if _, exact := req.Exact(); !exact && !req.Latest() {
		return 0, usageError(fmt.Sprintf("--host-package %q is a range; it takes one exact version (1.2.3 or v1.2.3)", q.hostPackage))
	}
	load := config.LoadWith
	if q.session {
		load = config.LoadSessionWith
	}
	cfg, err := load(q.configFile, preflight.FactorySource(context.Background(), q.configFile, q.factoryFile))
	if err != nil {
		return 0, usageError(err.Error())
	}
	if cfg, err = cfg.WithAbsRecordDir(); err != nil {
		return run.ExitRefused, err
	}
	marker := prmarker.Marker{Name: cfg.GitHub.Marker, Logins: cfg.GitHub.Logins}
	if q.pr != 0 && marker.Name == "" {
		return 0, usageError("--pr needs a [github] table (marker and logins) in the config")
	}
	asked, err := q.origin()
	if err != nil {
		return 0, usageError(err.Error())
	}
	login, err := cfg.Login(q.poolLogin)
	if err != nil {
		return run.ExitRefused, err
	}
	text := map[string]string{}
	files := map[string]string{"prompt": q.prompt, "ssh key": login.SSHKeyFile}
	if !q.session {
		files["triage prompt"] = q.triagePrompt
	}
	for name, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return run.ExitRefused, fmt.Errorf("the %s cannot be read: %w", name, err)
		}
		text[name] = string(data)
	}
	ssh, err := podssh.NewClient([]byte(text["ssh key"]))
	if err != nil {
		return run.ExitRefused, err
	}
	modelKey, deployKey, err := q.keys(cfg)
	if err != nil {
		return run.ExitRefused, err
	}
	var secrets []run.Secret
	if q.session {
		for _, sf := range cfg.SecretFiles {
			value := os.Getenv(sf.Env)
			if value == "" {
				return run.ExitRefused, fmt.Errorf("%s must be set", sf.Env)
			}
			secrets = append(secrets, run.Secret{File: sf.File, Value: value})
		}
	}
	if _, err := os.Stat(q.resultPath); err == nil { // before the broker is touched
		return run.ExitRefused, fmt.Errorf("%s already exists: a paid run is not repeated for a head", q.resultPath)
	}
	ctx, stop := interrupt.Context()
	defer stop()
	var gh prmarker.PR
	if !q.session { // before the broker is touched
		if err := q.preflight(ctx, cfg, errs); err != nil {
			return run.ExitRefused, err
		}
		if q.pr != 0 {
			gh, err = q.connect(ctx)
			if err != nil {
				return run.ExitRefused, err
			}
			if why := marker.Refusal(ctx, gh, q.pr, q.head); why != "" {
				return run.ExitRefused, errors.New(why)
			}
		}
	}
	var usage []byte
	if cfg.HarnessName() == harness.OpenCode { // before the pool is asked for a pod
		usage = usageTool(ctx, q, errs)
	}
	nc, err := client.Connect(login.URL, login.CredentialsFile, "review")
	if err != nil {
		return run.ExitRefused, err
	}
	defer nc.Close()
	deps := run.Deps{
		Pool: client.NATS{Conn: nc},
		Dial: func(a pool.PodAccess) run.Pod {
			return podssh.Pod{Client: ssh, Target: podssh.Target{Address: a.Address, Port: a.Port, User: a.User}, HostKey: a.HostKey}
		},
		Publisher: publish.For(cfg, deployKey),
		Clock:     client.RealClock{},
		Say:       func(line string) { fmt.Fprintln(errs, line) },
	}
	if cfg.ModelLogin.Set() {
		deps.Model = modelSource(nc, cfg.Model, deps.Say)
	}
	code := run.Run(ctx, deps, run.Job{Config: cfg, Plan: q.plan, Branch: q.branch, Head: q.head, Prompt: text["prompt"], TriagePrompt: text["triage prompt"],
		ModelKey: modelKey, DeployKey: deployKey, ResultPath: q.resultPath, HeartbeatPath: q.heartbeatPath, Trial: q.trial, Origin: asked,
		Session: q.session, AfterArgs: q.afterArgs, Secrets: secrets, UsageTool: usage, HostPackage: q.hostPackage})
	if gh != nil && leftACost(code) {
		postCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second) // an interrupted run still leaves its marker
		_, note := marker.Post(postCtx, gh, q.pr, q.resultPath)
		cancel()
		if note != "" {
			fmt.Fprintln(errs, "review: "+note)
		}
	}
	if code != run.ExitRan && code != run.ExitNotRun && code != run.ExitRefused {
		return code, errors.New("the review did not finish")
	}
	return code, nil
}

// modelSource is the owner's model login: asked for over the broker, proved against OpenAI, its switch kept in the user's cache folder.
func modelSource(nc *nats.Conn, model string, say func(string)) *modellogin.Source {
	hc := &http.Client{}
	return &modellogin.Source{
		AskRaw: modellogin.AskNATS(nc),
		Check: func(ctx context.Context, token string) (modellogin.Verdict, error) {
			return modellogin.Check(ctx, hc, modellogin.OpenAIURL, model, token)
		},
		Switch: modellogin.DefaultSwitchFile(),
		Say:    say,
	}
}

// keys reads the model key, and the deploy key of an ssh repo_url, from the environment, else from the secrets files
// of the settings checkout's .env; the deploy key then from --deploy-key-file. A refusal names a variable, never a value.
func (q request) keys(cfg config.Config) (modelKey, deployKey string, err error) {
	from := q.settingsFrom
	if from == "" {
		from = "."
	}
	home, _ := os.UserHomeDir()
	lookup, err := secretfile.Lookup(from, os.Environ(), home)
	if err != nil {
		return "", "", err
	}
	if modelKey = lookup(cfg.ModelKeyEnv); modelKey == "" && !cfg.ModelLogin.Set() { // a subscription run needs no paid key
		return "", "", fmt.Errorf("%s (the model key) is set neither in the environment nor in the secrets files of %s", cfg.ModelKeyEnv, from)
	}
	if !cfg.NeedsDeployKey() {
		return modelKey, "", nil
	}
	if deployKey = lookup(cfg.DeployKeyEnv); deployKey == "" && q.deployKeyFile != "" {
		data, rerr := os.ReadFile(q.deployKeyFile)
		if rerr != nil {
			return "", "", fmt.Errorf("the deploy key file cannot be read: %w", rerr)
		}
		deployKey = string(data)
	}
	if strings.TrimSpace(deployKey) == "" {
		return "", "", fmt.Errorf("%s (the deploy key) is set neither in the environment, the secrets files of %s nor --deploy-key-file", cfg.DeployKeyEnv, from)
	}
	return modelKey, deployKey, nil
}

// preflight is `run`'s refusals before any lease: caps above the base branch's, and a head origin does not have.
func (q request) preflight(ctx context.Context, cfg config.Config, errs io.Writer) error {
	skipped, err := preflight.Caps(ctx, q.configFile, cfg)
	if err != nil {
		return err
	}
	if skipped != "" {
		fmt.Fprintln(errs, "review: caps not compared: "+skipped)
	}
	return preflight.Head(ctx, ".", q.branch, q.head)
}

// connect is the PR calls as the GitHub App whose settings the settings checkout holds, for the repository origin names.
func (q request) connect(ctx context.Context) (prmarker.PR, error) {
	return connectPR(ctx, q.settingsFrom)
}

// connectPR is connect for a settings checkout given by name.
func connectPR(ctx context.Context, settingsFrom string) (prmarker.PR, error) {
	from := settingsFrom
	if from == "" {
		from = "."
	}
	home, _ := os.UserHomeDir()
	s, err := githubapp.LoadSettings(from, os.Environ(), home)
	if err != nil {
		return nil, err
	}
	repo, err := githubapp.OriginRepo(ctx, ".")
	if err != nil {
		return nil, err
	}
	return &githubapp.Client{ClientID: s.ClientID, KeyFile: s.KeyFile, Repo: repo, Permissions: githubapp.ReadWrite}, nil
}

// leftACost is whether a run's status says it leased a pod, so its cost marker belongs on the PR: a refusal leased
// nothing, and the result file it finds may be an earlier run's.
func leftACost(code int) bool { return code != run.ExitRefused }
