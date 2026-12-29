package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/logins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// repeated is a flag that may be given more than once.
type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, " ") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// targetCommand is `dev-pod target setup|login|session`: an ssh machine of the machine file that is no pool pod.
func targetCommand(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "login" && args[0] != "session" && args[0] != "setup" && args[0] != "new-account") {
		return usageError("target needs setup, login, session or new-account")
	}
	if args[0] == "new-account" {
		return newAccountCommand(args[1:], out)
	}
	isSession, isSetup := args[0] == "session", args[0] == "setup"
	o := &targetOptions{session: isSession, setup: isSetup}
	required := []string{"target", "harness"}
	if isSetup {
		required = required[:1]
	}
	if _, err := parse("target "+args[0], args[1:], o.define, required...); err != nil {
		return err
	}
	if isSetup {
		return targetSetup(o.source, o.name, o.podTools, o.products, out)
	}
	if isSession {
		return targetSession(o.source, o.name, o.harness, o.plan, o.quickFix, o.words, o.cwd, o.token, o.products, out)
	}
	return targetLogin(o.source, o.name, o.harness, o.podTools, out)
}

// targetOptions are the flags of `dev-pod target login` and, with session set, of `target session`.
type targetOptions struct {
	session, setup                                             bool
	source                                                     *config.Source
	name, harness, plan, quickFix, words, cwd, token, podTools string
	products                                                   repeated
}

func (o *targetOptions) define(f *flag.FlagSet) {
	o.source = settingsFlags(f)
	f.StringVar(&o.name, "target", "", "the machine file's [[targets]] entry")
	if !o.session {
		f.StringVar(&o.podTools, "pod-tools", "", "a folder whose pod-login (pod-login.exe for Windows) is placed on the target in place of the release's")
	}
	if !o.setup {
		f.StringVar(&o.harness, "harness", "", strings.Join(config.Harnesses, ", "))
	}
	if o.setup {
		f.Var(&o.products, "product", "a product repo[:root] to clone and run the setup hook of (repeatable; default: every product of the target's entry); only the root . is taken")
	}
	if o.session {
		f.StringVar(&o.plan, "plan", "", "the plan's name (a slug): the session orchestrates it")
		f.StringVar(&o.quickFix, "quick-fix", "", "an issue key such as ABC-123: the session makes its quick fix (needs --words; in place of --plan)")
		f.StringVar(&o.words, "words", "", "the owner's words for --quick-fix, quoted in the first prompt")
		f.Var(&o.products, "product", "a product repo[:root] whose session hooks run, in the order given (repeatable; default: the plan's product); only the root . is taken")
		f.StringVar(&o.cwd, "cwd", "", "the folder on the target the harness starts in (default: the plan's worktree in the plan's product's clone, made when missing; a quick fix's, the clone)")
		f.StringVar(&o.token, "progress-token", "", "a file on the target the launcher exports as FOMO_PROGRESS_TOKEN_FILE (default: the Factory makes a token and reports the session's model use); with it the caller does its own reporting")
	}
}

// opened is the target's entry and a connection to it with its own key, which is never made when missing.
func opened(source *config.Source, name string) (config.Config, config.Target, target.Remote, error) {
	cfg, err := config.Load(*source)
	if err != nil {
		return cfg, config.Target{}, target.Remote{}, usageError(err.Error())
	}
	t, err := cfg.Target(name)
	if err != nil {
		return cfg, t, target.Remote{}, usageError(err.Error())
	}
	data, err := os.ReadFile(config.Path(cfg.TargetKey(t)))
	if err != nil {
		return cfg, t, target.Remote{}, fmt.Errorf("the key for the target %s cannot be read: %w", name, err)
	}
	client, err := podssh.NewClient(data)
	if err != nil {
		return cfg, t, target.Remote{}, err
	}
	return cfg, t, target.Remote{Client: client, Target: t}, nil
}

// loginFunc is the logins a harness's session needs, put on the target as `target login` does.
func loginFunc(cfg config.Config, t config.Target, remote target.Remote, podTools string) func(context.Context, string) ([]string, error) {
	var model *modellogin.Source
	if cfg.ModelLogin != nil {
		_, nc, cerr := connect(cfg, cfg.Pool.CredentialsFile) // the agents' login may ask models.login
		model = modelSource(nc, cerr, cfg.ModelLogin.Model)
	}
	return func(ctx context.Context, harness string) ([]string, error) {
		return target.Login(ctx, target.LoginRequest{Config: cfg, Target: t, Harness: harness, Remote: remote, Model: model, Getenv: os.Getenv, Suite: suiteVersion(), ToolsDir: podTools})
	}
}

func targetLogin(source *config.Source, name, harness, podTools string, out io.Writer) error {
	if !config.Known(harness) {
		return usageError("--harness is one of " + strings.Join(config.Harnesses, ", "))
	}
	if podTools != "" {
		if err := devpod.CheckToolsDir(podTools, "pod-login", "pod-login.exe"); err != nil {
			return usageError(err.Error())
		}
	}
	cfg, t, remote, err := opened(source, name)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	notes, err := loginFunc(cfg, t, remote, podTools)(ctx, harness)
	for _, n := range append(append([]string{}, cfg.Notes...), notes...) {
		fmt.Fprintln(out, n)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "the logins for a %s session are on the target %s\n", harness, name)
	return err
}

// targetSetup is `dev-pod target setup`: the account made ready for agent sessions, and each product's setup hook run. A failed
// product or login is named at the end, exit 3.
func targetSetup(source *config.Source, name, podTools string, products repeated, out io.Writer) error {
	var listed []target.Product
	for _, s := range products { // every refusal that needs no machine comes first
		p, err := target.ParseProduct(s)
		if err != nil {
			return usageError(err.Error())
		}
		listed = append(listed, p)
	}
	if podTools != "" {
		if err := devpod.CheckToolsDir(podTools, target.ToolFiles()...); err != nil {
			return usageError(err.Error())
		}
	}
	cfg, t, remote, err := opened(source, name)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	req := target.SetupRequest{
		Config: cfg, Remote: remote, Products: listed,
		Install:       target.InstallRequest{Suite: suiteVersion(), ToolsDir: podTools},
		CallerOrigin:  func(ctx context.Context, repo string) string { return target.OriginAddress(ctx, ".", repo) },
		CloneToken:    cloneToken(func(s string) { fmt.Fprintln(out, s) }),
		Login:         loginFunc(cfg, t, remote, podTools),
		ClaudeMissing: logins.ClaudeTokenNote(cfg),
		Out:           out,
		Say:           func(s string) { fmt.Fprintln(out, s) },
	}
	for _, n := range cfg.Notes {
		fmt.Fprintln(out, n)
	}
	res, err := target.Setup(ctx, req)
	if err != nil {
		return err
	}
	if len(res.Failed) > 0 {
		return fmt.Errorf("the set-up of the target %s failed for:\n  %s", name, strings.Join(res.Failed, "\n  "))
	}
	return nil
}

func targetSession(source *config.Source, name, harness, plan, quickFix, words, cwd, token string, products repeated, out io.Writer) error {
	if !config.Known(harness) {
		return usageError("--harness is one of " + strings.Join(config.Harnesses, ", "))
	}
	task, err := taskOf(plan, quickFix, words)
	if err != nil {
		return usageError(err.Error())
	}
	var listed []target.Product
	for _, s := range products { // every refusal that needs no machine comes first
		p, err := target.ParseProduct(s)
		if err != nil {
			return usageError(err.Error())
		}
		listed = append(listed, p)
	}
	ctx, stop := interrupt.Context()
	defer stop()
	var planProduct *target.Product
	if p, err := target.ProductOf(ctx, "."); err == nil {
		planProduct = &p
	} else if len(listed) == 0 {
		return usageError(err.Error())
	}
	if len(listed) == 0 {
		listed = []target.Product{*planProduct}
	}
	cfg, t, remote, err := opened(source, name)
	if err != nil {
		return err
	}
	req := target.SessionRequest{Config: cfg, Target: t, Task: task, Harness: harness, Remote: remote, Products: listed, Plan: planProduct,
		Cwd: cwd, ProgressToken: token, Local: session.System{}, CallerWindows: runtime.GOOS == "windows", Say: func(s string) { fmt.Fprintln(out, s) }}
	if cfg.Report != nil {
		req.Tokens = cistoreTokens{*cfg.Report}
	}
	return target.Start(ctx, req)
}

// cloneToken makes a read-only token for one repository from the App's settings of this checkout. With no App set the clone is
// anonymous, and say is told why, once, so a private repository's failed clone is not left with only git's message; any other
// refusal of the settings (another identity's App among them) stops the clone.
func cloneToken(say func(string)) func(ctx context.Context, address string) (string, error) {
	home, _ := os.UserHomeDir()
	return cloneTokenFrom(".", os.Environ(), home, say)
}

func cloneTokenFrom(dir string, env []string, home string, say func(string)) func(ctx context.Context, address string) (string, error) {
	app, appErr := githubapp.LoadSettings(dir, env, home)
	var once sync.Once
	return func(ctx context.Context, address string) (string, error) {
		var notSet *githubapp.NotSetError
		if errors.As(appErr, &notSet) {
			once.Do(func() {
				say(fmt.Sprintf("note: clones are anonymous: the App's settings were not found in %s (%v)", dir, appErr))
			})
			return "", nil
		}
		if appErr != nil {
			return "", fmt.Errorf("the App's settings in %s: %w", dir, appErr)
		}
		return target.MintCloneToken(ctx, &app, address, "")
	}
}

// podSetup is the clone and the git sign-in of an account's set-up, for a pod whose project has no [commands] setup.
func podSetup() *devpod.PodSetup {
	return &devpod.PodSetup{
		Origin: func(ctx context.Context, repo string) string { return target.OriginAddress(ctx, ".", repo) },
		Token:  cloneToken(func(s string) { fmt.Fprintln(os.Stderr, s) }),
		Clone: func(ctx context.Context, run devpod.Runner, address, dir, token string) (string, error) {
			return target.Clone(ctx, target.CloneRequest{Run: run, Repo: address, Dir: dir, Token: token})
		},
		SignIn: func(ctx context.Context, run devpod.Runner, clones []string) ([]string, error) {
			return target.SignIn(ctx, target.SignInRequest{Run: run, Clones: clones})
		},
	}
}
