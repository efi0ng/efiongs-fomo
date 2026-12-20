package start

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// plan is what a start has decided and read before it creates anything: the ref, and the project's files as text, so a missing or unusable one
// stops it while nothing costs money.
type plan struct {
	ref       string
	pool      string // the pool settings with their marks still in them (a trial's own prefixes and limits already given)
	keys      string // the log store's key names
	deployKey string // this computer's copy of the deploy key (a live box)
	appKey    string // the GitHub App's key file (a live box)
	program   []byte // a trial box's own set-up program
}

// refusal is the reason a start stops before it creates anything, "" when it goes on; err is a call that could not be made.
func (r *run) refuse(ctx context.Context) (p plan, refusal string, err error) {
	box, name := r.d.Box, r.o.Name
	if name != box.Droplet.Name {
		if why := box.Trial.Refusal(name); why != "" {
			return p, why, nil
		}
	}
	if r.o.ProgramFile != "" && !r.trial {
		return p, "a program file is only for a trial box: the live box runs the set-up its release pins", nil
	}
	if !r.trial {
		if why, err := r.loginsRefusal(ctx); why != "" || err != nil {
			return p, why, err
		}
	}
	var missing []string
	required := box.Secrets.Required
	if r.trial {
		required = box.Secrets.TrialRequired
	}
	for _, key := range required {
		if r.d.Values.Get(key) == "" {
			missing = append(missing, key)
		}
	}
	var keyFiles []string
	if !r.trial {
		keyFiles = append(keyFiles, r.d.DeployKeyFile)
		if f := r.d.Values.Get(box.Secrets.AppKeyFile); f != "" {
			keyFiles = append(keyFiles, f)
		}
	}
	for _, f := range keyFiles {
		if _, err := os.Stat(f); err != nil {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 {
		return p, "missing: " + strings.Join(missing, ", "), nil
	}
	if !r.trial {
		if why := r.appRefusal(ctx); why != "" {
			return p, why, nil
		}
	}
	p.ref = r.o.Ref
	if !r.trial && p.ref == "" {
		if p.ref, err = r.d.NewestRelease(ctx); err != nil || p.ref == "" {
			return p, "could not find the newest tooling release on GitHub; pass --ref to name one", nil
		}
	}
	if r.trial && p.ref == "" {
		p.ref = "HEAD"
	}
	if err := r.d.Preflight(ctx); err != nil {
		return p, err.Error(), nil
	}
	return r.readFiles(p)
}

// loginsRefusal is why starting the live box would replace the only login set this computer keeps while another box's pool is still on the tailnet:
// that pool would be unreachable and unswept.
func (r *run) loginsRefusal(ctx context.Context) (string, error) {
	host, ok := r.d.Pool(r.d.LiveFolder).Login()
	if !ok || host == "" {
		return "", nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return "", err
	}
	for _, peer := range st.Peer {
		for _, ip := range peer.TailscaleIPs {
			if ip != host {
				continue
			}
			named := peer.HostName
			if named == "" {
				named = host
			}
			if named == r.o.Name {
				return "", nil
			}
			stop := "ci-box stop"
			if named != r.d.Box.Droplet.Name {
				stop += " --name " + named
			}
			return fmt.Sprintf("this PC's pool logins are for the box %s (%s), which is still on the tailnet; starting another box would replace them: stop that one first (%s)", named, host, stop), nil
		}
	}
	return "", nil
}

// appRefusal is why the GitHub App in the computer's secrets may not be the box's (it is not the landing bot, or cannot sign in).
func (r *run) appRefusal(ctx context.Context) string {
	box := r.d.Box
	login, err := r.d.AppLogin(ctx, r.d.Values.Get(box.Daemon.ClientIDSecret), r.d.Values.Get(box.Secrets.AppKeyFile))
	if err != nil {
		return fmt.Sprintf("the GitHub App in .env could not sign in: %v", err)
	}
	if login != box.Landing.BotLogin {
		return fmt.Sprintf("the GitHub App in .env signs in as %s; the box's daemon must be %s", login, box.Landing.BotLogin)
	}
	return ""
}

// readFiles reads what the start will put on the box: the project's pool settings (a trial's own prefixes and short limits given) and log store key
// names, the keys of a live box, and a trial's own program.
func (r *run) readFiles(p plan) (plan, string, error) {
	box := r.d.Box
	text, err := readText(box.Root, box.Pool.Template)
	if err != nil {
		return p, err.Error(), nil
	}
	if r.trial {
		if text, err = poolfile.Trial(text, box.Trial, r.o.Name); err != nil {
			return p, err.Error(), nil
		}
	}
	p.pool = text
	if p.keys, err = readText(box.Root, box.PC.CistoreConfig); err != nil {
		return p, err.Error(), nil
	}
	if r.trial {
		if r.o.ProgramFile != "" {
			if p.program, err = os.ReadFile(r.o.ProgramFile); err != nil {
				return p, "the program file cannot be read", nil
			}
		}
		return p, "", nil
	}
	data, err := os.ReadFile(r.d.DeployKeyFile)
	if err != nil {
		return p, "the deploy key cannot be read", nil
	}
	p.deployKey = lf(string(data))
	if data, err = os.ReadFile(r.d.Values.Get(box.Secrets.AppKeyFile)); err != nil {
		return p, "the GitHub App's key file cannot be read", nil
	}
	p.appKey = lf(string(data))
	return p, "", nil
}

// providerKeys are the names of the settings that hold the pool providers' keys, in the order the pool file lists them.
func providerKeys(text string) ([]string, error) {
	filled, err := poolfile.Fill(text, []string{"TAILNET_IP", "CREDENTIALS_FILE", "AGENT_PUBLIC_KEY"}, map[string]string{"TAILNET_IP": "0.0.0.0", "CREDENTIALS_FILE": "x", "AGENT_PUBLIC_KEY": "x"})
	if err != nil {
		return nil, err
	}
	var c pool.Config
	if _, err := toml.Decode(filled, &c); err != nil {
		return nil, fmt.Errorf("the pool settings cannot be read: %w", err)
	}
	var keys []string
	if c.Rental != nil {
		for _, e := range c.Rental.Providers {
			keys = append(keys, e.KeyEnv)
		}
	}
	return keys, nil
}

func readText(root, rel string) (string, error) {
	data, err := os.ReadFile(joinRoot(root, rel))
	if err != nil {
		return "", fmt.Errorf("%s cannot be read", rel)
	}
	return lf(string(data)), nil
}

// lf is text with Windows and old Mac line ends as line feeds: the box is Linux.
func lf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func joinRoot(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
