// Package stop is `ci-box stop`: it ends the jobs, then the pool's service, then sweeps the pool's pods, then destroys the one Droplet it saw, for the
// box file's box, a product box or a trial's. Every call outside goes through Deps, which a test fakes. A job, pool or broker that does not answer is said and
// never keeps the Droplet alive.
package stop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

const (
	// waitLimit is the longest a --wait stop waits for a landing; the Services Monitor gives `stop --wait` 90 minutes in all.
	waitLimit = 60 * time.Minute
	// endLimit is all the ending of a box may take before the Droplet goes (the Monitor gives `stop --force` 20 minutes); the Droplet's deletion has its own.
	endLimit    = 12 * time.Minute
	deleteLimit = 3 * time.Minute
	sshLimit    = time.Minute
)

// ErrRefused is a stop that was refused or did not finish; the reason was said on the output.
var ErrRefused = errors.New("refused")

// Cloud is the part of DigitalOcean a stop uses.
type Cloud interface {
	Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error)
	DeleteDroplet(ctx context.Context, id int64) error
	Firewalls(ctx context.Context, name string) ([]cloud.Firewall, error)
	DeleteFirewall(ctx context.Context, id string) error
	Size(ctx context.Context, slug string) (cloud.Size, error)
}

// Pool is this computer's login to a box's pool, which also removes the pool's pods.
type Pool interface {
	status.Pool
	// Prefixes are the pod name prefixes the saved settings give: an error means they cannot be read.
	Prefixes() (pod, landing string, err error)
	// Sweep removes every pod with the saved settings' pool prefix and the given landing prefix (the box's own, not the saved file's) through the providers,
	// with this computer's keys, and says which went. reserve fills the landing table of a saved file that has none.
	Sweep(ctx context.Context, landing string, reserve int) (removed []string, err error)
}

// Deps is everything outside the decisions of a stop.
type Deps struct {
	Box     *cibox.Box
	Cloud   Cloud
	Tailnet tailnet.Reader
	SSH     remote.Runner
	// Pool is this computer's login in a credentials folder.
	Pool func(folder string) Pool
	// Folder is the credentials folder of the box being stopped, the live box's or a trial's own.
	Folder string
	// Template is the box's pool settings as text: the live box's pod prefixes are the ones it gives.
	Template func() (string, error)
	// Pinned is nil when the box's folder has the pin, which names the program the sweep runs.
	Pinned func() error
	Sleep  func(ctx context.Context, d time.Duration) error
	Now    func() time.Time
	Out    io.Writer
}

// Options are the command line.
type Options struct {
	// Name is the box's own name: the Droplet's, or a trial's.
	Name        string
	Wait, Force bool
}

type run struct {
	d     Deps
	o     Options
	trial bool
	// product is a product box, which has no daemon and no pool: what it may be busy with is its job service's jobs.
	product bool
	// serves is a trial that serves (`start --serve`): its daemon lands, so it is ended as the live box is.
	serves bool
	// tail is the tailnet as it was when the box was looked for.
	tail tailnet.Status
	// requested is whether this run made the daemon's stop request, so only it takes it back.
	requested bool
}

func (r *run) say(format string, a ...any) { fmt.Fprintf(r.d.Out, format+"\n", a...) }

// Run stops the box. It acts only on the Droplet it saw first: a newer box of the same name is never its to destroy. A refusal is said and returns
// ErrRefused; a plain trial box has no landing to ask about, and a product box, a trial's too, is asked about its jobs.
func Run(ctx context.Context, d Deps, o Options) error {
	if o.Name == "" {
		o.Name = d.Box.Droplet.Name
	}
	r := &run{d: d, o: o, trial: o.Name != d.Box.Droplet.Name, product: d.Box.Product != nil}
	if r.trial {
		if why := d.Box.Trial.Refusal(o.Name); why != "" {
			r.say("%s", why)
			return ErrRefused
		}
	}
	r.serves = r.trial && !r.product && cibox.Serves(d.Folder)
	droplets, err := d.Cloud.Droplets(ctx, o.Name)
	if err != nil {
		return err
	}
	var seen *cloud.Droplet
	var peer *tailnet.Box
	if len(droplets) > 0 {
		seen = &droplets[0]
		if st, err := d.Tailnet.Status(ctx); err == nil { // a tailnet that cannot be read is a box that cannot be asked
			r.tail = st
			if found, ok := st.Find(o.Name); ok {
				peer = &found
			}
		}
	}
	if seen != nil && !o.Force { // before the box is touched: without the sweep its rented pods would stay running
		ip := ""
		if peer != nil {
			ip = peer.IP
		}
		if err := r.sweepable(ip); err != nil {
			return err
		}
	}
	state := landingIdle
	if seen != nil && (!r.trial || r.product || r.serves) {
		state = landingUnknown
		if peer != nil {
			state = r.busy(ctx, peer.IP)
		}
	}
	action := decide(seen != nil, state, o.Wait, o.Force)
	daemon := (!r.trial || r.serves) && !r.product // a box whose daemon can be asked to start no more
	if peer != nil && !o.Force && daemon && (action == actDestroy || action == actWait) {
		if err := r.stopFile(ctx, peer.IP, true); err != nil { // no new landing starts from here on
			return err
		}
		if action == actDestroy {
			if again := r.busy(ctx, peer.IP); again != landingIdle { // one started since we asked, or this reading failed
				action, state = decide(true, again, o.Wait, false), again
			}
		}
	}
	if action == actRefuse {
		if peer != nil && !o.Force && !r.product {
			r.takeBack(ctx, peer.IP)
		}
		r.say("%s", r.refusal(state))
		return ErrRefused
	}
	if action == actWait {
		if done, err := r.waitForLanding(ctx, seen, peer); done || err != nil {
			return err
		}
		if err := r.sweepable(peer.IP); err != nil { // the pin may have gone during the wait
			r.takeBack(ctx, peer.IP)
			return err
		}
	}
	return r.end(ctx, seen, peer)
}

// sweepable refuses a stop that would sweep and has no pin: ended without the sweep, the box would leave its rented pods running.
func (r *run) sweepable(ip string) error {
	if _, sweeps, _ := r.sweepLogins(ip); !sweeps {
		return nil
	}
	if err := r.d.Pinned(); err != nil {
		r.say("%v (or use --force to destroy the box without sweeping its pool's pods)", err)
		return ErrRefused
	}
	return nil
}

// takeBack withdraws the stop request this run made, if it made one; a failure is said.
func (r *run) takeBack(ctx context.Context, ip string) {
	if err := r.stopFile(ctx, ip, false); err != nil {
		r.say("%v", err)
	}
}

type action int

const (
	actNothing action = iota
	actDestroy
	actWait
	actRefuse
)

// decide is what stop does: a running landing is waited for (wait) or the stop refused; force destroys the box anyway; a box that could not be asked
// is not destroyed without force either.
func decide(boxExists bool, landing landing, wait, force bool) action {
	switch {
	case !boxExists:
		return actNothing
	case force || landing == landingIdle:
		return actDestroy
	case landing == landingRunning && wait:
		return actWait
	}
	return actRefuse
}

func (r *run) refusal(l landing) string {
	if l == landingRunning {
		return "A " + r.work() + " is running on the box. Use --wait to let it finish, or --force to destroy the box now."
	}
	return "The box could not be asked whether a " + r.work() + " is running. Use --force to destroy it anyway."
}

// work is what a box may be busy with.
func (r *run) work() string {
	if r.product {
		return "job"
	}
	return "landing"
}

// waitForLanding waits for the box's running landing, or a product box's jobs, to finish. done is true when the stop is over (the box went away meanwhile, or the wait ran out
// and nothing was destroyed); err is the error the stop ends with.
func (r *run) waitForLanding(ctx context.Context, seen *cloud.Droplet, peer *tailnet.Box) (done bool, err error) {
	r.say("a %s is running; waiting for it to finish", r.work())
	deadline := r.d.Now().Add(waitLimit)
	for {
		found, err := r.d.Cloud.Droplets(ctx, r.o.Name)
		if err != nil {
			return true, err
		}
		if !hasID(found, seen.ID) {
			r.say("Droplet %d is already gone; nothing to stop", seen.ID)
			return true, nil
		}
		if r.busy(ctx, peer.IP) == landingIdle {
			return false, nil
		}
		if r.d.Now().After(deadline) {
			if !r.product {
				r.takeBack(ctx, peer.IP)
			}
			r.say("the %s finishing did not happen within %d minutes; nothing was destroyed", r.work(), int(waitLimit/time.Minute))
			return true, ErrRefused
		}
		if err := r.d.Sleep(ctx, 15*time.Second); err != nil {
			return true, err
		}
	}
}

func hasID(droplets []cloud.Droplet, id int64) bool {
	for _, x := range droplets {
		if x.ID == id {
			return true
		}
	}
	return false
}
