package stop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const (
	// jobsWait is how long the jobs have to end after they are interrupted: the job service's grace time and a margin.
	jobsWait   = 150 * time.Second
	jobsPoll   = 5 * time.Second
	serviceLim = 30 * time.Second
)

// end is the end of the box: the jobs, then the pool's service and the sweep of its pods, then the Droplet (seen is nil when there is none).
// Everything before the Droplet is bounded and a failure is said, never waited on: the box goes either way.
func (r *run) end(ctx context.Context, seen *cloud.Droplet, peer *tailnet.Box) error {
	d := r.d
	if seen == nil {
		r.say("%s: nothing to stop", r.o.Name)
		r.sayLeft(ctx)
		r.clearTrial()
		return nil
	}
	price, priceKnown := 0.0, true
	if size, err := d.Cloud.Size(ctx, seen.SizeSlug); err != nil {
		priceKnown = false
	} else {
		price = size.PriceHourly
	}
	ip := ""
	if peer != nil {
		ip = peer.IP
	}
	endCtx, cancel := context.WithTimeout(ctx, endLimit)
	if ip != "" {
		r.stopJobs(endCtx, ip)
		if r.serves { // no job or review of its own starts beside the sweep
			r.stopService(endCtx, ip, d.Box.Services.Daemon, "the daemon", "")
		}
	}
	if !r.product {
		r.endPool(endCtx, ip)
	}
	if ip != "" { // its node goes now rather than when Tailscale notices
		_, _ = d.SSH.Run(endCtx, ip, "tailscale logout", nil, sshLimit)
	}
	cancel()
	if errors.Is(ctx.Err(), context.Canceled) {
		return errors.New("interrupted")
	}
	del, stop := context.WithTimeout(context.WithoutCancel(ctx), deleteLimit)
	defer stop()
	if err := r.destroy(del, seen); err != nil {
		return err
	}
	now := d.Now()
	cost := "unknown"
	if priceKnown {
		cost = fmt.Sprintf("$%.4f", status.Uptime(seen.CreatedAt, now).Hours()*price)
	}
	r.say("destroyed Droplet %d: up %s, cost %s", seen.ID, status.Words(status.Uptime(seen.CreatedAt, now)), cost)
	r.sayLeft(del)
	if r.serves && d.Box.Central != nil {
		r.say("its trial product boxes are Droplets of their own: stop each with `ci-box stop --product P --name NAME`")
	}
	r.clearTrial()
	return nil
}

// destroy deletes this Droplet only (a newer box of the same name is not ours), then the shared firewall when no other box needs it.
func (r *run) destroy(ctx context.Context, seen *cloud.Droplet) error {
	if err := r.d.Cloud.DeleteDroplet(ctx, seen.ID); err != nil {
		return fmt.Errorf("the Droplet %d could not be destroyed: %w", seen.ID, err)
	}
	left, err := r.d.Cloud.Droplets(ctx, r.o.Name)
	if err != nil {
		return err
	}
	for _, x := range left {
		if x.ID != seen.ID {
			return nil // another box of this name needs the firewall
		}
	}
	firewalls, err := r.d.Cloud.Firewalls(ctx, r.o.Name)
	if err != nil {
		return err
	}
	for _, f := range firewalls {
		if err := r.d.Cloud.DeleteFirewall(ctx, f.ID); err != nil {
			return err
		}
	}
	return nil
}

// sayLeft is the line the Services Monitor reads: what is left in DigitalOcean under the box's name.
func (r *run) sayLeft(ctx context.Context) {
	droplets, err := r.d.Cloud.Droplets(ctx, r.o.Name)
	if err != nil {
		r.say("left in DigitalOcean: could not be read (%v)", err)
		return
	}
	firewalls, err := r.d.Cloud.Firewalls(ctx, r.o.Name)
	if err != nil {
		r.say("left in DigitalOcean: could not be read (%v)", err)
		return
	}
	r.say("left in DigitalOcean: %d Droplets, %d firewalls", len(droplets), len(firewalls))
}

// clearTrial removes a trial's own credentials folder from this computer, and only a trial's: its folder is below the live box's, named by it.
func (r *run) clearTrial() {
	folder := r.d.Folder
	if !r.trial || filepath.Base(folder) != r.o.Name || filepath.Base(filepath.Dir(folder)) != "trials" {
		return
	}
	if err := os.RemoveAll(folder); err != nil {
		r.say("the trial's logins could not be removed from %s (%v)", folder, err)
		return
	}
	r.say("the trial's logins are removed from %s", folder)
}

// jobsAsk is the job service's reply to verb, read on the box as the daemon's user, and why there is none.
func (r *run) jobsAsk(ctx context.Context, ip, verb string) (jobs.Reply, string) {
	res, err := r.d.SSH.Run(ctx, ip, status.JobsCommand(r.d.Box, verb), nil, sshLimit)
	if err != nil {
		return jobs.Reply{}, "no answer from the box"
	}
	var reply jobs.Reply
	if !status.ReadReply(res.Output, &reply) {
		return jobs.Reply{}, "no readable reply"
	}
	if !reply.OK {
		if reply.Error != "" {
			return jobs.Reply{}, reply.Error
		}
		return jobs.Reply{}, "no readable reply"
	}
	return reply, ""
}

func running(reply jobs.Reply) []string {
	var ids []string
	for _, j := range reply.Jobs {
		if j.State == jobs.StateRunning {
			ids = append(ids, j.ID)
		}
	}
	return ids
}

// stopJobs asks the job service which jobs run, asks it to interrupt every one (a job's tool releases its pod), then waits until none runs, at most the
// grace time and a margin. A service that does not answer is said and the stop goes on: the sweep removes what a job left.
func (r *run) stopJobs(ctx context.Context, ip string) {
	before, _ := r.jobsAsk(ctx, ip, "list")
	ids := running(before)
	reply, why := r.jobsAsk(ctx, ip, "stop") // asked even when nothing ran: a job may have started since the list
	if why != "" {
		r.say("the job service did not answer (%s); going on", why)
		return
	}
	for _, id := range running(reply) {
		if !contains(ids, id) { // the reply lists only jobs not yet ended, so a job that ends on the interrupt at once is missing from it
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	r.say("jobs interrupted: %s; waiting up to %d s for them to end", strings.Join(ids, ", "), int(jobsWait/time.Second))
	if len(running(reply)) == 0 {
		r.say("the jobs ended")
		return
	}
	deadline := r.d.Now().Add(jobsWait)
	for r.d.Now().Before(deadline) {
		if r.d.Sleep(ctx, jobsPoll) != nil {
			break
		}
		if listing, why := r.jobsAsk(ctx, ip, "list"); why == "" && len(running(listing)) == 0 {
			r.say("the jobs ended")
			return
		}
	}
	r.say("jobs still running after %d s: %s; the pool's sweep removes their pods", int(jobsWait/time.Second), strings.Join(ids, ", "))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// sweepLogins says whether the stop sweeps: the box is one with a pool and this computer has a saved login that is this
// box's. why says what is wrong with a saved login that is not.
func (r *run) sweepLogins(ip string) (want poolfile.Prefixes, sweeps bool, why string) {
	if r.product {
		return want, false, ""
	}
	login := r.d.Pool(r.d.Folder)
	host, has := login.Login()
	if !has { // a box that never had a pool, or one this computer did not make
		return want, false, ""
	}
	want, why = r.loginsAreTheBoxs(login, host, ip)
	return want, why == "", why
}

// endPool stops the pool's service, waits for it to be inactive (no new pod after the sweep), stops the log store's, and removes every pod of the pool
// through the providers from this computer, only with logins that are this box's.
func (r *run) endPool(ctx context.Context, ip string) {
	login := r.d.Pool(r.d.Folder)
	want, sweeps, why := r.sweepLogins(ip)
	if sweeps {
		r.sayDevPods(ctx, login)
	}
	if ip != "" {
		r.stopService(ctx, ip, r.d.Box.Services.Pool, "the pool service", "; sweeping anyway")
		r.stopService(ctx, ip, r.d.Box.Services.Cistore, "cistore serve", "")
	}
	if why != "" {
		r.say("pool sweep skipped: %s; look with `pod-pool list --provider`", why)
		return
	}
	if !sweeps {
		return
	}
	if err := r.d.Pinned(); err != nil {
		r.say("pool pods not swept: %v; look with `pod-pool list --provider`", err)
		return
	}
	removed, err := login.Sweep(ctx, want.Landing, want.Reserve)
	if err != nil {
		r.say("pool sweep failed (%v); look with `pod-pool list --provider`", err)
		return
	}
	r.say("pool pods removed: %d", len(removed))
}

// stopService stops a service on the box with one bounded systemctl stop, which returns when the unit is inactive. A failure is said.
func (r *run) stopService(ctx context.Context, ip, service, what, after string) {
	res, err := r.d.SSH.Run(ctx, ip, "systemctl stop "+service, nil, serviceLim)
	switch {
	case err != nil:
		r.say("%s was not confirmed stopped (%v)%s", what, err, after)
	case res.Code != 0:
		r.say("%s did not stop (%d: %s)%s", what, res.Code, tail(res.Output, 120), after)
	}
}

func tail(text string, n int) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	if len(line) > n {
		line = line[len(line)-n:]
	}
	return string(line)
}

// sayDevPods says the dev pods the stop leaves running (a dev pod outlives the pool; the sweep never removes one), or that the pool cannot say.
func (r *run) sayDevPods(ctx context.Context, login Pool) {
	reply, err := login.List(ctx)
	if err != nil {
		r.say("dev pods: can't tell (the pool does not answer); look with `dev-pod list` or `pod-pool list --provider`")
		return
	}
	var names []string
	for _, p := range reply.Pods {
		if p.Kind == pool.KindDev {
			names = append(names, p.Name)
		}
	}
	if len(names) > 0 {
		r.say("dev pods left running: %s; end one with `dev-pod drop <name>` (by ssh while the pool is down)", strings.Join(names, ", "))
	}
}
