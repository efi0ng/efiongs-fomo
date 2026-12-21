package target

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// SessionRequest is a session to start on a target.
type SessionRequest struct {
	Config  config.Config
	Target  config.Target
	Task    session.Task
	Harness string
	Remote  Remote
	// Products are the products whose session hooks run, in this order. Plan is the plan's own product (the repository the plan's
	// worktree is in): it must be among the target's clones; another product that is missing is skipped with a warning.
	Products []Product
	Plan     *Product
	// Cwd is the folder on the target the harness starts in (the plan's product's clone when empty); ProgressToken names a file on
	// the target that the launcher exports as FOMO_PROGRESS_TOKEN_FILE (the variable is not set when empty). The caller makes both.
	Cwd, ProgressToken string
	Local              session.Local
	CallerWindows      bool // the caller's machine is Windows: the line to run by hand is quoted its way
	Say                func(string)
}

// Start places the launcher and the first prompt on the target and opens the session in a Herdr tab (or says the line that
// starts it). Every refusal comes before anything is sent. The prompt, which holds the owner's words, is the upload's input; the
// ssh line holds paths only.
func Start(ctx context.Context, q SessionRequest) error {
	t, r := q.Target, q.Remote
	clones, err := q.clones(ctx)
	if err != nil {
		return err
	}
	cwd := q.Cwd
	if cwd == "" {
		if q.Plan == nil {
			return errors.New("the folder to start in is needed: --cwd, or a plan's product whose clone it is")
		}
		cwd = clones.dir(*q.Plan)
	}
	for _, p := range []string{cwd, q.ProgressToken} {
		if p != "" && !t.PathOK(p) {
			return fmt.Errorf("%q is not an absolute plain path on the target", p)
		}
	}
	if q.Config.KnownHostsFile == "" {
		return errors.New("known_hosts_file is needed to start a session on a target: its ssh line holds the target's host key to that file")
	}
	if err := devpod.PinHostKey(config.Path(q.Config.KnownHostsFile), t.Address, t.Port, t.HostKey); err != nil {
		return fmt.Errorf("the target's host key could not be pinned in %s (%v)", q.Config.KnownHostsFile, err)
	}
	launcher, err := q.placeLauncher(ctx)
	if err != nil {
		return err
	}
	note := ""
	if q.Config.Session != nil {
		note = q.Config.Session.Note
	}
	prompt := r.Join("prompts", q.Task.Name()+".txt")
	if err := r.Upload(ctx, prompt, []byte(q.Task.Prompt(note))); err != nil {
		return fmt.Errorf("the first prompt could not be put on the target (%v)", err)
	}
	line := q.launcherLine(launcher, prompt, cwd, clones)
	words, err := session.OpenTab(ctx, q.Local, q.Task.Name(), q.sshArgv(line), q.CallerWindows)
	if err != nil {
		return err
	}
	q.Say(words)
	return nil
}

// clone is a product and where its clone is on the target.
type clone struct {
	Product Product
	Dir     string
}

type clonelist []clone

func (c clonelist) dir(p Product) string {
	for _, x := range c {
		if x.Product == p {
			return x.Dir
		}
	}
	return ""
}

// clones are the clones of the products, in order. The plan's product missing is a refusal; another is a warning and skipped.
func (q SessionRequest) clones(ctx context.Context) (clonelist, error) {
	var out clonelist
	for _, p := range q.Products {
		required := q.Plan != nil && p == *q.Plan
		dir, ok := q.Target.Products[p.Repo]
		if ok {
			var err error
			if ok, err = q.Remote.Exists(ctx, dir); err != nil {
				return nil, fmt.Errorf("the target %s could not be asked whether the clone of %s is there (%v)", q.Target.Name, p, hostKeyWords(err, q.Target.Name))
			}
		}
		switch {
		case ok:
			out = append(out, clone{p, dir})
		case required:
			return nil, fmt.Errorf("the plan's product %s has no clone on the target %s (products in the machine file, and the folder there)", p, q.Target.Name)
		default:
			q.Say(fmt.Sprintf("warning: the product %s has no clone on the target %s: its hooks are skipped", p, q.Target.Name))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no product has a clone on the target")
	}
	if q.Plan != nil && out.dir(*q.Plan) == "" && q.Cwd == "" {
		return nil, fmt.Errorf("the plan's product %s is not among the products, so --cwd is needed", *q.Plan)
	}
	return out, nil
}

func hostKeyWords(err error, name string) error {
	if HostKeyChanged(err) {
		return fmt.Errorf("it shows a host key other than the machine file's host_key; nothing was sent to %s", name)
	}
	return err
}

// placeLauncher puts the Factory's launcher in the target's folder, for the target's system, and returns its path.
func (q SessionRequest) placeLauncher(ctx context.Context) (string, error) {
	t, r := q.Target, q.Remote
	model := r.Join(ModelFileName)
	tools, err := pins.All()
	if err != nil {
		return "", err
	}
	pinned := PinnedFolders(r, tools)
	file, text := r.Join("fomo-session"), session.LauncherScript(session.LauncherSettings{ModelFile: model, Place: session.PlaceTarget, ReportDir: r.Join("reporter"), PathFirst: t.PathFirst, ToolsFirst: pinned})
	if t.Windows() {
		file = r.Join("fomo-session.ps1")
		text = session.WindowsLauncherScript(session.WindowsSettings{ModelFile: model, Temp: r.Join("tmp"), ReportDir: r.Join("reporter"), PathFirst: t.PathFirst, ToolsFirst: pinned})
	}
	if err := r.Upload(ctx, file, []byte(text)); err != nil {
		return "", fmt.Errorf("the launcher could not be put on the target (%v)", hostKeyWords(err, t.Name))
	}
	if err := r.MakeRunnable(ctx, file); err != nil {
		return "", fmt.Errorf("the launcher could not be made runnable (%v)", err)
	}
	return file, nil
}

// launcherLine is the command line of the target's ssh shell that runs the launcher: paths and product names, no secret and no
// word of the prompt.
func (q SessionRequest) launcherLine(launcher, prompt, cwd string, clones clonelist) string {
	if q.Target.Windows() {
		entries := make([]string, len(clones))
		for i, c := range clones {
			entries[i] = c.Product.String() + "=" + c.Dir
		}
		line := `pwsh -NoProfile -File "` + launcher + `" ` + q.Harness + ` -PromptFile "` + prompt + `" -Products "` + strings.Join(entries, "|") + `" -Cwd "` + cwd + `"`
		if q.ProgressToken != "" {
			line += ` -ProgressToken "` + q.ProgressToken + `"`
		}
		return line
	}
	words := []string{podssh.Quote(launcher), q.Harness, "--prompt-file", podssh.Quote(prompt)}
	for _, c := range clones {
		words = append(words, "--product", podssh.Quote(c.Product.String()+"="+c.Dir))
	}
	words = append(words, "--cwd", podssh.Quote(cwd))
	if q.ProgressToken != "" {
		words = append(words, "--progress-token", podssh.Quote(q.ProgressToken))
	}
	return strings.Join(words, " ")
}

// sshArgv is the terminal's ssh command: the caller's key only, nothing asked, the target's host key held to the known-hosts
// file it was pinned in.
func (q SessionRequest) sshArgv(line string) []string {
	key := q.Target.KeyFile
	if key == "" {
		key = q.Config.SSHKeyFile
	}
	return []string{"ssh", "-tt", "-i", config.Path(key), "-p", strconv.Itoa(q.Target.Port), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
		"-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + strings.ReplaceAll(config.Path(q.Config.KnownHostsFile), `\`, "/"),
		q.Target.User + "@" + q.Target.Address, line}
}
