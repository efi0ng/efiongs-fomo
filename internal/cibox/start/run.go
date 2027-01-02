package start

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

const (
	// startLimit is all a start may take, a central Droplet's and its product boxes' together. The Services Monitor gives it
	// three hours (180 minutes): 170 here, then cleanupLimit for the one box a start was building when they ran out, which
	// leaves 5 for the launcher.
	startLimit   = 170 * time.Minute
	cleanupLimit = 5 * time.Minute
	sshLimit     = time.Minute
)

type run struct {
	d     Deps
	o     Options
	trial bool
	ip    string // the box's tailnet address once it is on the tailnet
	dns   string // and its whole tailnet name
}

// Run builds the box; a box file's live central Droplet then sees to its product boxes. A refusal is said and returns
// ErrRefused before anything is created. A failure or an interrupt takes the box being built off the tailnet and destroys
// only the Droplet this start created for it, on a context of its own; the first error is the one returned.
func Run(ctx context.Context, d Deps, o Options) error {
	if o.Product != "" {
		if o.Check {
			return (&run{d: d, o: o}).refused("--check is for a central Droplet's start.")
		}
		return runProduct(ctx, d, o)
	}
	if o.Central != "" {
		r := &run{d: d, o: o}
		return r.refused("--central is for a product box: give --product.")
	}
	if o.Name == "" {
		o.Name = d.Box.Droplet.Name
	}
	if o.Size == "" {
		o.Size = d.Box.Droplet.Size
	}
	r := &run{d: d, o: o, trial: o.Name != d.Box.Droplet.Name}
	if why := r.serveOptions(); why != "" {
		return r.refused(why)
	}
	ctx, stop := context.WithTimeout(ctx, startLimit)
	defer stop()
	p, why, err := r.refusals(ctx)
	if err != nil {
		return err
	}
	if o.Check {
		return r.check(ctx, why)
	}
	if why != "" {
		return r.refused(why)
	}
	if err := r.create(ctx, p); err != nil || r.trial {
		return err
	}
	return r.products(ctx)
}

// refusals is what a central Droplet's start has read, and why it does not go on, "" when nothing here stops it.
func (r *run) refusals(ctx context.Context) (p plan, why string, err error) {
	if why, err = r.servingRefusal(ctx, true); why != "" || err != nil {
		return p, why, err
	}
	o, why := centralOptions(r.d.Box, r.o)
	if why != "" {
		return p, why, nil
	}
	r.o = o
	if p, why, err = r.refuse(ctx); why != "" || err != nil {
		return p, why, err
	}
	return p, r.listedRefusal(p.computers), nil
}

// create builds the box, unless one of its name stands in the way. What it will be without is said first.
func (r *run) create(ctx context.Context, p plan) error {
	d, o := r.d, r.o
	why, err := r.standing(ctx)
	if err != nil {
		return err
	}
	if why != "" {
		return r.refused(why)
	}
	if d.Box.Central != nil {
		r.sayServing()
		r.sayOff()
	}
	if r.trial && d.Box.Central != nil {
		if err := cibox.MarkServing(d.Folder, o.Serve); err != nil {
			return err
		}
	}
	return r.build(ctx, p)
}

func (r *run) refused(why string) error {
	r.say("%s", why)
	return ErrRefused
}

func (r *run) say(format string, a ...any) { fmt.Fprintf(r.d.Out, format+"\n", a...) }

// created is what the start made that it must take back.
type created struct {
	droplet  int64  // 0: none known
	firewall string // "": none made by this start; another start of the same name may have made one of its own
	// unsure is a create call whose answer was lost, so a Droplet may exist that this start does not know.
	unsure bool
}

func (r *run) build(ctx context.Context, p plan) error {
	ctx, stop := context.WithTimeout(ctx, startLimit)
	defer stop()
	d, name := r.d, r.o.Name
	firewalls, err := d.Cloud.Firewalls(ctx, name)
	if err != nil {
		return err
	}
	for _, f := range firewalls { // left behind by a box that failed to start
		if err := d.Cloud.DeleteFirewall(ctx, f.ID); err != nil {
			return err
		}
	}
	size, err := d.Cloud.Size(ctx, r.o.Size)
	if err != nil {
		return err
	}
	region := r.o.Region
	if region == "" {
		if region, err = r.pickRegion(ctx, size); err != nil {
			return err
		}
	}
	r.say("creating %s in %s", r.o.Size, region)
	tok, err := d.Tailscale.Token(ctx)
	if err != nil {
		return err
	}
	authKey, err := d.Tailscale.NewKeyWith(ctx, tok, r.tag(), name+" box", authKeyLife)
	if err != nil {
		return err
	}
	var made created
	var peer *tailnet.Box
	droplet, err := r.bringUp(ctx, region, authKey, &made, &peer, p)
	if err != nil {
		r.cleanUp(ctx, peer, made)
		return failure(ctx, err)
	}
	if d.Box.Product == nil { // a product box has no pool of its own
		if reply, err := d.Pool(d.Folder).List(ctx); err == nil && len(reply.FailedProviders) > 0 {
			r.say("%s", status.PoolText(reply))
		}
	}
	on := ""
	if !r.trial && d.Box.Product != nil {
		on = " on " + p.ref
	}
	r.say("box ready%s: ssh root@%s  (Droplet %d, $%s an hour)", on, peer.IP, droplet.ID, status.PriceText(size.PriceHourly))
	return nil
}

// tag is the tailnet tag of the new box, which the box file names for a central Droplet and for each product box.
func (r *run) tag() string {
	if p := r.d.Box.Product; p != nil {
		return p.Tag
	}
	return r.d.Box.Central.Droplet.Tag
}

// failure is the error a failed start returns: an interrupt is said so, anything else is as it was.
func failure(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("interrupted")
	}
	return err
}

func (r *run) pickRegion(ctx context.Context, size cloud.Size) (string, error) {
	regions, err := r.d.Cloud.Regions(ctx)
	if err != nil {
		return "", err
	}
	open := map[string]bool{}
	for _, x := range regions {
		open[x.Slug] = x.Available
	}
	available := regionsFor(size.Regions, open)
	type measured struct {
		region string
		rtt    time.Duration
		ok     bool
	}
	var all []measured
	for _, region := range available {
		rtt, ok := r.d.RoundTrip(ctx, probeHost(region))
		all = append(all, measured{region, rtt, ok})
	}
	slices.SortStableFunc(all, func(a, b measured) int {
		switch {
		case a.ok != b.ok:
			if a.ok {
				return -1
			}
			return 1
		case a.rtt < b.rtt:
			return -1
		case a.rtt > b.rtt:
			return 1
		}
		return 0
	})
	words := make([]string, len(all))
	for i, m := range all {
		words[i] = m.region + " none"
		if m.ok {
			words[i] = fmt.Sprintf("%s %.0f", m.region, float64(m.rtt)/float64(time.Millisecond))
		}
	}
	r.say("round trip to each region (ms): %s", strings.Join(words, ", "))
	if len(all) == 0 || !all[0].ok {
		return "", errors.New("no available region could be measured; pass --region")
	}
	return all[0].region, nil
}

// bringUp makes the firewall and the Droplet, waits for the box on the tailnet and sets it up. made and peer say what exists the moment it does, so a
// failure at any later point can take it back.
func (r *run) bringUp(ctx context.Context, region, authKey string, made *created, peer **tailnet.Box, p plan) (cloud.Droplet, error) {
	d, name := r.d, r.o.Name
	var zero cloud.Droplet
	key, err := d.Cloud.EnsureKey(ctx)
	if err != nil { // an email is no reason to have no server
		r.say("DigitalOcean will email a root password for this Droplet, which the set-up locks: its ssh key could not be registered (%v)", err)
		key = 0
	}
	if err := d.Cloud.EnsureTag(ctx, name); err != nil {
		return zero, err
	}
	wall, err := d.Cloud.CreateFirewall(ctx, firewallRequest(name))
	if err != nil {
		return zero, err
	}
	made.firewall = wall.ID
	droplet, err := d.Cloud.CreateDroplet(ctx, dropletRequest(name, region, r.o.Size, d.Box.Droplet.Image, userData(authKey, name), key))
	if err != nil {
		made.unsure = mayExist(err)
		return zero, err
	}
	made.droplet = droplet.ID
	if err := r.wait(ctx, "the Droplet becoming active", 5, 5*time.Second, func() (bool, error) {
		x, err := d.Cloud.Droplet(ctx, droplet.ID)
		return x.Status == "active", err
	}); err != nil {
		return zero, err
	}
	if err := r.wait(ctx, "the box joining Tailscale", 8, 10*time.Second, func() (bool, error) {
		st, err := d.Tailnet.Status(ctx)
		if err != nil {
			return false, err
		}
		found, ok := st.Find(name)
		if ok {
			*peer = &found
		}
		return ok, nil
	}); err != nil {
		return zero, err
	}
	box := *peer
	r.ip, r.dns = box.IP, box.DNS
	if r.dns == "" {
		return zero, errors.New("the tailnet gives the box no name: switch MagicDNS on in Tailscale's console")
	}
	// A machine that held the name when this one joined leaves it "<name>-1", and every file would keep that.
	if joined, _, _ := strings.Cut(r.dns, "."); !strings.EqualFold(joined, r.o.Name) {
		return zero, fmt.Errorf("the box joined the tailnet as %s, not %[2]s, so no client would find it: an old machine holds the name. Delete %[2]s in Tailscale's console (Machines), then start again", joined, r.o.Name)
	}
	r.say("on Tailscale as %s (%s)", box.Name, box.IP)
	if err := r.wait(ctx, "Tailscale SSH to the box", 3, 5*time.Second, func() (bool, error) {
		res, err := d.SSH.Run(ctx, box.IP, "true", nil, sshLimit)
		return err == nil && res.Code == 0, ctx.Err()
	}); err != nil {
		return zero, err
	}
	if d.Box.Product != nil { // no pool, broker or log store of its own: nothing to reach yet
		return droplet, r.installProduct(ctx, p)
	}
	if err := r.install(ctx, p); err != nil {
		return zero, err
	}
	if err := r.installPool(ctx, p); err != nil {
		return zero, err
	}
	return droplet, r.reached(ctx, box.IP)
}

// mayExist is whether a failed create call may have made the Droplet all the same: a refusal (4xx) did not, no answer or an unreadable one may have.
func mayExist(err error) bool {
	var refused *cloud.Error
	if errors.As(err, &refused) {
		return refused.Status < 400 || refused.Status >= 500
	}
	return true
}

// wait polls probe every interval until it says done; it fails after minutes with the words of the Python's.
func (r *run) wait(ctx context.Context, what string, minutes int, every time.Duration, probe func() (bool, error)) error {
	deadline := r.d.Now().Add(time.Duration(minutes) * time.Minute)
	for {
		done, err := probe()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if r.d.Now().After(deadline) {
			return fmt.Errorf("%s did not happen within %d minutes", what, minutes)
		}
		if err := r.d.Sleep(ctx, every); err != nil {
			return err
		}
	}
}

// cleanUp takes the box off the tailnet and destroys what this start made, and only that: a newer Droplet of the same name is not ours. It runs on a
// context of its own, so an interrupt does not stop it. When it cannot delete the Droplet, or the create call's answer was lost, one line says the
// Droplet may still be running and how to stop it.
func (r *run) cleanUp(ctx context.Context, peer *tailnet.Box, made created) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
	defer stop()
	d, name := r.d, r.o.Name
	r.say("start failed; destroying the box")
	if peer != nil { // its node goes now, so the next box gets the name rather than "<name>-1"
		if _, err := d.SSH.Run(ctx, peer.IP, "tailscale logout", nil, sshLimit); err != nil {
			r.say("the box did not leave the tailnet (%v); its node goes when Tailscale notices", err)
		}
	}
	stopCommand := "ci-box stop"
	if b := d.Box.Product; b != nil {
		stopCommand += " --product " + b.Box
	}
	if r.trial {
		stopCommand += " --name " + name
	}
	if made.droplet != 0 {
		if err := d.Cloud.DeleteDroplet(ctx, made.droplet); err != nil {
			r.say("the Droplet %d could not be destroyed (%v) and may still be running: stop it with `%s`", made.droplet, err, stopCommand)
			return // its firewall stays: it is what shields a Droplet that is still up
		}
	} else if made.unsure {
		r.say("DigitalOcean's answer to the create call was lost, so a Droplet may be running: stop it with `%s`", stopCommand)
	}
	left, err := d.Cloud.Droplets(ctx, name)
	if err != nil {
		r.say("the firewall was kept: the Droplets of %s could not be listed (%v)", name, err)
		return
	}
	for _, x := range left {
		if x.ID != made.droplet {
			return // another box of this name needs the firewall
		}
	}
	if made.firewall != "" {
		err = d.Cloud.DeleteFirewall(ctx, made.firewall)
	}
	if err != nil {
		r.say("the firewall could not be deleted (%v)", err)
	}
}
