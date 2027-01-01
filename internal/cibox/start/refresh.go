package start

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// A started central Droplet has a new address and new logins, so a product box that stayed up is locked out until it is
// given them. Nothing here creates or destroys: a product box is only ever built by `start --product` that found no Droplet.

// ErrNoBox is a product box that has no Droplet: it is off. There is nothing to refresh, and only `start --product` builds it.
var ErrNoBox = errors.New("it has no Droplet")

// askAgain is the time between two asks of a job service that does not answer, for askMinutes: a job on a box that only
// was slow to answer must not be stopped.
const (
	askMinutes = 1
	askAgain   = 10 * time.Second
)

// Refresh gives a live product box that is up the central Droplet's logins and address, unless its job service answers
// with those it has. d.Box is the box file's, and name a product box's or its repository. An error names the box and
// what to run; ErrNoBox, wrapped, is a box with no Droplet. Run again after any failure, it finishes the work.
func Refresh(ctx context.Context, d Deps, name string) error {
	product, err := d.Box.ProductNamed(name)
	if err != nil {
		return err
	}
	central := d.Box.Droplet.Name
	d.Box = d.Box.ProductBoxOf(product)
	r := &run{d: d, o: Options{Product: product.Box, Name: product.Box}}
	err = r.refresh(ctx, central)
	var told *unfinished
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNoBox) || errors.As(err, &told):
		return fmt.Errorf("the product box %s: %w", product.Box, err)
	case ctx.Err() != nil:
		err = cutShort(ctx)
	}
	return fmt.Errorf("the product box %s: %w. Nothing was destroyed: run `ci-box start --product %s` again", product.Box, err, product.Box)
}

// unfinished is a box that another start would not finish, so its error names its own commands.
type unfinished struct{ box string }

func (e *unfinished) Error() string {
	return fmt.Sprintf("it was never finished (it has no job service): run `ci-box stop --product %s` and then `ci-box start --product %s`", e.box, e.box)
}

func (r *run) refresh(ctx context.Context, central string) error {
	box := r.d.Box
	name := box.Droplet.Name
	droplets, err := r.d.Cloud.Droplets(ctx, name)
	if err != nil {
		return err
	}
	if len(droplets) == 0 {
		return ErrNoBox
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return err
	}
	peer, ok := st.Find(name)
	switch {
	case droplets[0].Status == "off":
		return errors.New("its Droplet exists and is off, not running: power it on in DigitalOcean first")
	case droplets[0].Status != "active":
		return fmt.Errorf("its Droplet exists and is %s, not running", droplets[0].Status)
	case !ok:
		return errors.New("its Droplet exists and is not on the tailnet")
	}
	r.ip = peer.IP
	finished, err := r.exists(ctx, path.Join("/etc/systemd/system", box.Services.Jobs+".service"))
	if err != nil {
		return err
	}
	if !finished {
		return &unfinished{name}
	}
	answered, reached := false, false
	_ = r.wait(ctx, "the job service answering", askMinutes, askAgain, func() (bool, error) {
		answered, reached = r.askJobs(ctx)
		return answered, ctx.Err()
	})
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case answered:
		r.say("%s: its job service answers, so nothing was changed", name)
		return nil
	case !reached: // not known to be locked out: a job on it must not be stopped
		return errors.New("it could not be reached over ssh")
	}
	return r.giveLogins(ctx, central)
}

// giveLogins writes the central Droplet's logins and address on the box and has the box's own set-up apply them. The
// job service's files are root's until that set-up, so a refresh cut off before it still finds no answer.
func (r *run) giveLogins(ctx context.Context, central string) error {
	box := r.d.Box
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return err
	}
	peer, ok := st.Find(central)
	if !ok {
		return fmt.Errorf("the central Droplet %s is not on the tailnet", central)
	}
	text, err := remote.Get(ctx, r.d.SSH, r.ip, cibox.ProductCopy)
	if err != nil {
		return err
	}
	note, err := cibox.ParseProductNote(string(text))
	if err != nil {
		return err
	}
	logins, why := r.readLogins(ctx, box, central, peer.IP)
	if why != "" {
		return errors.New(why)
	}
	if holdKeys(logins) {
		reads, err := r.readsKeys(ctx, box, r.ip)
		if err != nil {
			return err
		}
		if !reads {
			return fmt.Errorf("its release cannot read the new keys: run `ci-box stop --product %[1]s` and then `ci-box start --product %[1]s`", box.Droplet.Name)
		}
	}
	note.Broker = fmt.Sprintf("nats://%s:%d", peer.DNS, box.Pool.BrokerPort)
	box.Product.Broker = note.Broker
	r.say("%s: its job service does not answer: giving it the logins of %s", box.Droplet.Name, central)
	if err := r.putLogins(ctx, plan{logins: logins}); err != nil {
		return err
	}
	changed, err := note.Text()
	if err != nil {
		return err
	}
	if err := r.put(ctx, cibox.ProductCopy, []byte(changed), 0o600); err != nil {
		return err
	}
	if err := r.setUpUnderService(ctx); err != nil {
		return err
	}
	// The set-up's unit has started it again, and it may hold a job by now: a start leaves a running service alone.
	if _, err := r.run(ctx, "start the job service", "systemctl start "+box.Services.Jobs, nil, scriptLimit); err != nil {
		r.showUnits(ctx, []string{box.Services.Jobs})
		return err
	}
	if err := r.awaitJobs(ctx); err != nil {
		return err
	}
	r.say("%s: it has the new logins and its job service answers", box.Droplet.Name)
	// Locked out, it could not update itself. Its 20-minute timer is what catches a start that fails here.
	if _, err := r.run(ctx, "start the self-update", "systemctl start --no-block "+cibox.ProductUpdate+".service", nil, sshLimit); err != nil {
		r.say("%s: %v; its timer runs it within 20 minutes", box.Droplet.Name, err)
	}
	return nil
}

// askJobs asks the product box's job service what it runs, with the box's own address and login, so an answer proves
// both. reached is false when no result came from the box, which says nothing of the job service.
func (r *run) askJobs(ctx context.Context) (answered, reached bool) {
	res, err := r.d.SSH.Run(ctx, r.ip, status.JobsCommand(r.d.Box, "list"), nil, sshLimit)
	if err != nil || res.Code < 0 || res.Code == sshFailed { // below 0: ssh itself was killed
		return false, false
	}
	var reply jobs.Reply
	return res.Code == 0 && status.ReadReply(res.Output, &reply) && reply.OK, true
}

// sshFailed is ssh's own exit code, not the command's.
const sshFailed = 255

// awaitJobs waits for the job service just started: systemd is done once the program runs, not once it answers the
// central daemon over the broker.
func (r *run) awaitJobs(ctx context.Context) error {
	err := r.wait(ctx, "the job service answering", jobsWait, 5*time.Second, func() (bool, error) {
		answered, _ := r.askJobs(ctx)
		return answered, ctx.Err()
	})
	if err != nil && ctx.Err() == nil {
		r.showUnits(ctx, []string{r.d.Box.Services.Jobs})
	}
	return err
}
