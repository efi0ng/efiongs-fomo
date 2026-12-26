package start

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
)

// plan is what a start has decided and read before it creates anything: the ref, and the project's files as text, so a missing or unusable one
// stops it while nothing costs money.
type plan struct {
	ref        string
	pool       string   // the pool settings with their marks still in them (a trial's own prefixes and limits already given)
	keys       string   // the log store's key names
	deployKeys []string // this computer's deploy keys, one for each of the box's RepoKeys (a live box)
	appKey     string   // the GitHub App's key file (a live box)
	program    []byte   // a trial box's own set-up program
	tree       []byte   // a trial product box's clone, as a tar
	logins     [][]byte // a product box's, as the central Droplet keeps them, in the order of loginFiles
	settings   string   // a product box's settings file: this computer's values of the names its jobs read
	// launcherURL and launcherSHA are the pinned launcher a central Droplet's or product box's fresh box fetches.
	launcherURL, launcherSHA string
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
	if !r.keyed() {
		required = box.Secrets.TrialRequired
	}
	for _, key := range required {
		if r.d.Values.Get(key) == "" {
			missing = append(missing, key)
		}
	}
	var keyFiles []string
	if r.keyed() {
		for _, k := range box.RepoKeys() {
			keyFiles = append(keyFiles, r.keyFile(k))
		}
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
	if r.keyed() {
		if why := r.appRefusal(ctx); why != "" {
			return p, why, nil
		}
	}
	p.ref = r.o.Ref
	if !r.trial && p.ref == "" {
		p.ref = r.o.Target // the tip of the branch its daemon lands on
	}
	if r.trial && p.ref == "" {
		p.ref = "HEAD"
	}
	if err := r.d.Preflight(ctx); err != nil {
		return p, err.Error(), nil
	}
	if box.Central != nil {
		if p.launcherURL, p.launcherSHA, err = r.d.Launcher(); err != nil {
			return p, err.Error(), nil
		}
	}
	return r.readFiles(p)
}

// loginsRefusal is why starting the live box would replace the only login set this computer keeps while another box's pool is still on the tailnet:
// that pool would be unreachable and unswept. A serving trial replaces none, but the box they are for may be a daemon of the same repositories.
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
			why := "starting another box would replace them"
			if r.o.Serve {
				why = "a serving trial lands and reviews what a live box does"
			}
			stop := "ci-box stop"
			switch {
			case r.d.Box.Central != nil && r.d.Box.Trial.Refusal(named) != "": // a project's box, which a box file's commands do not know
				stop += " --config <its project's factory.toml> --name " + named
			case named != r.d.Box.Droplet.Name:
				stop += " --name " + named
			}
			return fmt.Sprintf("this PC's pool logins are for the box %s (%s), which is still on the tailnet; %s: stop that one first (%s)", named, host, why, stop), nil
		}
	}
	return "", nil
}

// appRefusal is why the GitHub App in the computer's secrets may not be the box's (it is not the landing bot, or cannot sign in).
func (r *run) appRefusal(ctx context.Context) string {
	return r.d.Box.AppRefusal(ctx, r.d.Values.Get, r.d.AppLogin)
}

// readFiles reads what the start will put on the box: the project's pool settings (a trial's own prefixes and short limits given) and log store key
// names, the keys of a live box, and a trial's own program.
func (r *run) readFiles(p plan) (plan, string, error) {
	box := r.d.Box
	text, err := box.PoolTemplate()
	if err != nil {
		return p, box.Pool.Template + " cannot be read", nil
	}
	text = cibox.LF(text)
	if r.trial {
		if text, err = poolfile.Trial(text, box.Trial, r.o.Name); err != nil {
			return p, err.Error(), nil
		}
	}
	p.pool = text
	keys, err := box.StoreKeys()
	if err != nil {
		return p, box.PC.CistoreConfig + " cannot be read", nil
	}
	p.keys = cibox.LF(keys)
	if r.o.ProgramFile != "" {
		if p.program, err = os.ReadFile(r.o.ProgramFile); err != nil {
			return p, "the program file cannot be read", nil
		}
	}
	if !r.keyed() {
		return p, "", nil
	}
	var why string
	if p.deployKeys, why = r.readKeys(); why != "" {
		return p, why, nil
	}
	data, err := os.ReadFile(r.d.Values.Get(box.Secrets.AppKeyFile))
	if err != nil {
		return p, "the GitHub App's key file cannot be read", nil
	}
	p.appKey = cibox.LF(string(data))
	return p, "", nil
}

// keyFile is this computer's copy of a deploy key.
func (r *run) keyFile(k cibox.RepoKey) string {
	return filepath.Join(r.d.Home, filepath.FromSlash(k.File))
}

// readKeys reads the deploy key of each repository the box clones.
func (r *run) readKeys() (keys []string, refusal string) {
	for _, k := range r.d.Box.RepoKeys() {
		data, err := os.ReadFile(r.keyFile(k))
		if err != nil {
			return nil, "the deploy key " + r.keyFile(k) + " cannot be read"
		}
		keys = append(keys, cibox.LF(string(data)))
	}
	return keys, ""
}
