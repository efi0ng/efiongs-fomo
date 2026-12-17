package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// repeated is a flag that may be given more than once.
type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, " ") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// targetCommand is `dev-pod target login|session`: an ssh machine of the machine file that is no pool pod.
func targetCommand(args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "login" && args[0] != "session") {
		return usageError("target needs login or session")
	}
	isSession := args[0] == "session"
	o := &targetOptions{session: isSession}
	if _, err := parse("target "+args[0], args[1:], o.define, "target", "harness"); err != nil {
		return err
	}
	if isSession {
		return targetSession(o.source, o.name, o.harness, o.plan, o.quickFix, o.words, o.cwd, o.token, o.products, out)
	}
	return targetLogin(o.source, o.name, o.harness, o.podTools, out)
}

// targetOptions are the flags of `dev-pod target login` and, with session set, of `target session`.
type targetOptions struct {
	session                                                    bool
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
	f.StringVar(&o.harness, "harness", "", strings.Join(config.Harnesses, ", "))
	if o.session {
		f.StringVar(&o.plan, "plan", "", "the plan's name (a slug): the session orchestrates it")
		f.StringVar(&o.quickFix, "quick-fix", "", "an issue key such as ABC-123: the session makes its quick fix (needs --words; in place of --plan)")
		f.StringVar(&o.words, "words", "", "the owner's words for --quick-fix, quoted in the first prompt")
		f.Var(&o.products, "product", "a product repo[:root] whose session hooks run, in the order given (repeatable; default: the plan's product); only the root . is taken")
		f.StringVar(&o.cwd, "cwd", "", "the folder on the target the harness starts in (default: the plan's product's clone)")
		f.StringVar(&o.token, "progress-token", "", "a file on the target the launcher exports as FOMO_PROGRESS_TOKEN_FILE")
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
	key := t.KeyFile
	if key == "" {
		key = cfg.SSHKeyFile
	}
	data, err := os.ReadFile(config.Path(key))
	if err != nil {
		return cfg, t, target.Remote{}, fmt.Errorf("the key for the target %s cannot be read: %w", name, err)
	}
	client, err := podssh.NewClient(data)
	if err != nil {
		return cfg, t, target.Remote{}, err
	}
	return cfg, t, target.Remote{Client: client, Target: t}, nil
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
	var model *modellogin.Source
	if cfg.ModelLogin != nil {
		_, nc, cerr := connect(cfg, cfg.Pool.CredentialsFile) // the agents' login may ask models.login
		model = modelSource(nc, cerr, cfg.ModelLogin.Model)
	}
	ctx, stop := interrupt.Context()
	defer stop()
	notes, err := target.Login(ctx, target.LoginRequest{Config: cfg, Target: t, Harness: harness, Remote: remote, Model: model, Getenv: os.Getenv, Suite: suiteVersion(), ToolsDir: podTools})
	for _, n := range append(append([]string{}, cfg.Notes...), notes...) {
		fmt.Fprintln(out, n)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "the logins for a %s session are on the target %s\n", harness, name)
	return err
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
	return target.Start(ctx, target.SessionRequest{Config: cfg, Target: t, Task: task, Harness: harness, Remote: remote, Products: listed, Plan: planProduct,
		Cwd: cwd, ProgressToken: token, Local: session.System{}, CallerWindows: runtime.GOOS == "windows", Say: func(s string) { fmt.Fprintln(out, s) }})
}
