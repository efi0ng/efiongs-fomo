package start

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// `ci-box start --product` builds a product box: a Droplet of the product's size with the product's own tag, the
// product's clone and settings, and the Factory's release, which sets up the job service and nothing else of the
// Factory's. It is given the product's read-only deploy key, its own logins to the central Droplet and the pods' key,
// and no other secret.

// ProductQuery is what to read of a product's repository, with the deploy key in KeyFile.
type ProductQuery struct {
	Repo, URL, KeyFile string
	// HostKey is the git host's published key, the one the box trusts.
	HostKey string
	// Ref is a branch or tag, "" for the repository's default branch.
	Ref string
	// Settings is the path of the product box's settings file.
	Settings string
	// Tree asks for the whole tree too, which a trial box is sent.
	Tree bool
}

// ProductSource is the product's files at the branch or tag read: the branch or tag itself, the two files a product box
// is made from and, when asked, the tree as a tar.
type ProductSource struct {
	Ref, FactoryToml, Settings string
	Tree                       []byte
}

// runProduct is Run for a product box. Everything that can refuse it is asked before anything is created.
func runProduct(ctx context.Context, d Deps, o Options) error {
	r := &run{d: d, o: o}
	product, err := d.Box.ProductNamed(o.Product)
	if err != nil {
		return r.refused(err.Error())
	}
	if r.o.Name == "" {
		r.o.Name = product.Box
	}
	r.trial = r.o.Name != product.Box
	central, why := centralOf(d.Box, r.o, r.trial)
	if why != "" {
		return r.refused(why)
	}
	if why := r.serveOptions(); why != "" {
		return r.refused(why)
	}
	box := d.Box.ProductBoxOf(product)
	why, err = r.servingRefusal(ctx, false)
	if err != nil {
		return err
	}
	if why != "" {
		return r.refused(why)
	}
	p, why, err := r.refuseProduct(ctx, box, central)
	if err != nil {
		return err
	}
	if why != "" {
		return r.refused(why)
	}
	return r.create(ctx, p)
}

// centralOf is the central Droplet a product box belongs to, or why the options cannot say: a trial never reaches the
// live one.
func centralOf(box *cibox.Box, o Options, trial bool) (central, refusal string) {
	switch {
	case o.Target != "":
		return "", "--target is for a product's one box; a product box's target is the [plan] base of the product's factory.toml."
	case !trial && o.ProgramFile != "":
		return "", "a program file is only for a trial box: the live box runs the set-up its release pins"
	case !trial && o.Central != "":
		return "", "--central is for a trial product box; a live one belongs to the box file's Droplet."
	case !trial:
		return box.Droplet.Name, ""
	}
	if why := box.Trial.Refusal(o.Name); why != "" {
		return "", why
	}
	if o.Central == "" {
		return "", "a trial product box needs a trial central Droplet: give --central."
	}
	return o.Central, box.Trial.Refusal(o.Central)
}

// refuseProduct reads what the start will put on the box and leaves the run with the product box: its files read from
// the product's repository, and the central Droplet it belongs to found on the tailnet.
func (r *run) refuseProduct(ctx context.Context, box *cibox.Box, central string) (p plan, refusal string, err error) {
	keys := box.RepoKeys()
	keyFile := r.keyFile(keys[0])
	if _, err := os.Stat(keyFile); err != nil { // the read of the product's repository needs it, a trial's too
		return p, "missing: " + keyFile, nil
	}
	if err := r.d.Preflight(ctx); err != nil {
		return p, err.Error(), nil
	}
	if p.launcherURL, p.launcherSHA, err = r.d.Launcher(); err != nil {
		return p, err.Error(), nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return p, "", err
	}
	peer, ok := st.Find(central)
	if !ok {
		return p, fmt.Sprintf("the central Droplet %s is not on the tailnet: a product box takes its jobs from it, so start it first", central), nil
	}
	product := box.Product
	source, err := r.d.Product(ctx, ProductQuery{Repo: product.Repo, URL: box.Droplet.Repo, KeyFile: keyFile, HostKey: box.Droplet.HostKey,
		Ref: r.o.Ref, Settings: product.Settings, Tree: !r.keyed()})
	if err != nil {
		return p, fmt.Sprintf("%s could not be read with %s: %v", product.Repo, keyFile, err), nil
	}
	if err := box.ReadProduct(source.FactoryToml, source.Settings); err != nil {
		return p, err.Error(), nil
	}
	product.Branch, product.Broker = source.Ref, fmt.Sprintf("nats://%s:%d", peer.IP, box.Pool.BrokerPort)
	why, err := r.centralServes(ctx, central, peer.IP)
	if err != nil {
		return p, "", err
	}
	if why != "" {
		return p, why, nil
	}
	if p.logins, why = r.readLogins(ctx, box, central, peer.IP); why != "" {
		return p, why, nil
	}
	r.d.Box = box
	if r.o.Size == "" {
		r.o.Size = box.Droplet.Size
	}
	p.ref = source.Ref
	if r.o.ProgramFile != "" {
		if p.program, err = os.ReadFile(r.o.ProgramFile); err != nil {
			return p, "the program file cannot be read", nil
		}
	}
	if !r.keyed() {
		p.tree = source.Tree
		return p, "", nil
	}
	if p.settings, why = r.productSettings(); why != "" {
		return p, why, nil
	}
	p.deployKeys, why = r.readKeys()
	return p, why, nil
}

// productSettings is what this computer gives the product box's settings file, "" for nothing: its values of the names
// the box takes. A value set here under a name the box file does not list is said, so it is not thought to be at work.
func (r *run) productSettings() (text, refusal string) {
	box := r.d.Box
	for _, name := range []string{box.Landing.SpendKey, box.Landing.ReadyKey} {
		if name != "" && r.d.Values.Get(name) != "" && !slices.Contains(box.Names.Box, name) {
			r.say("%s is set on this computer and is not in the box file's settings.box, so %s does not get it", name, box.Droplet.Name)
		}
	}
	text, err := envfile.Dump(box.SecretPairs(r.d.Values.Get, box.Names.Box, false))
	if err != nil {
		return "", err.Error()
	}
	return text, ""
}

// installProduct puts on a product box what it is made from, then has the Factory's release set it up: the deploy key,
// what the box knows of itself, the product's clone and the box's logins. A plain trial box gets the clone's tree
// instead, and no key.
func (r *run) installProduct(ctx context.Context, p plan) error {
	box := r.d.Box
	note, err := box.Note()
	if err != nil {
		return err
	}
	if r.keyed() {
		if err := r.putKeys(ctx, p); err != nil {
			return err
		}
	}
	if err := r.put(ctx, cibox.ProductCopy, []byte(note), 0o600); err != nil {
		return err
	}
	if r.keyed() {
		err = r.clone(ctx, p.ref, box.Product.Dir)
	} else {
		err = r.unpack(ctx, box.Product.Dir, p.tree)
	}
	if err == nil && p.program != nil {
		err = r.put(ctx, cibox.TrialProgram, p.program, 0o755)
	}
	if err == nil {
		err = r.markServing(ctx)
	}
	if err != nil {
		return err
	}
	if p.settings != "" { // before the set-up, which keeps the file and gives it to the daemon's user
		if err := r.put(ctx, box.SettingsFile(), []byte(p.settings), 0o600); err != nil {
			return err
		}
	}
	if err := r.putHostFile(ctx); err != nil {
		return err
	}
	if err := r.putLogins(ctx, p); err != nil { // before the set-up, which gives them to the daemon's user
		return err
	}
	if err := r.setUp(ctx, p, r.trial); err != nil {
		return err
	}
	if r.keyed() {
		if err := r.putProofs(ctx, p); err != nil {
			return err
		}
	}
	if _, err := r.run(ctx, "start the job service", "systemctl start "+box.Services.Jobs, nil, scriptLimit); err != nil {
		r.showUnits(ctx, []string{box.Services.Jobs})
		return err
	}
	// systemd is done once the program runs, not once it answers the central daemon over the broker.
	if err := r.wait(ctx, "the job service answering", jobsWait, 5*time.Second, func() (bool, error) {
		res, err := r.d.SSH.Run(ctx, r.ip, status.JobsCommand(box, "list"), nil, sshLimit)
		var reply jobs.Reply
		return err == nil && res.Code == 0 && status.ReadReply(res.Output, &reply) && reply.OK, ctx.Err()
	}); err != nil {
		if ctx.Err() == nil {
			r.showUnits(ctx, []string{box.Services.Jobs})
		}
		return err
	}
	return nil
}

// jobsWait is the minutes a product box's job service has to answer once it is started.
const jobsWait = 2
