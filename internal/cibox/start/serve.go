package start

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// A trial of a box file that serves (--serve) is given the live box's keys and set up to land and review as it does,
// under a trial's names. Two daemons would do both to the same repositories, so one starts only while no other this
// computer knows of is up. A plain trial is given none of the keys and runs no daemon.

// keyed is whether the box is given the live box's keys: the live box, or a trial that serves.
func (r *run) keyed() bool { return !r.trial || r.o.Serve }

// serveOptions is why --serve cannot be: it is a box file's trials' alone.
func (r *run) serveOptions() string {
	switch {
	case !r.o.Serve:
		return ""
	case !r.trial:
		return "--serve is for a box file's trial: the live box serves already."
	}
	return ""
}

// servingRefusal is why no --serve trial starts beside the box file's live central Droplet, and why a box with a
// daemon (the live central Droplet or a serving trial) does not start while another serving trial is up.
func (r *run) servingRefusal(ctx context.Context, daemon bool) (string, error) {
	central := r.d.Box // the box file's: no product box's yet
	if r.o.Serve {
		if why, err := r.loginsRefusal(ctx); why != "" || err != nil { // another box's, which the box file may not know
			return why, err
		}
		up, err := r.d.Cloud.Droplets(ctx, central.Droplet.Name)
		if err != nil {
			return "", err
		}
		if len(up) > 0 {
			return fmt.Sprintf("the box file's central Droplet %s is up: its daemon lands and reviews the same repositories, so stop it before a trial serves them", central.Droplet.Name), nil
		}
	}
	if !daemon || !r.keyed() {
		return "", nil
	}
	trials, err := os.ReadDir(filepath.Join(r.d.LiveFolder, "trials"))
	if err != nil {
		return "", nil // no trial was ever started here
	}
	for _, t := range trials {
		if t.Name() == r.o.Name || !cibox.Serves(filepath.Join(r.d.LiveFolder, "trials", t.Name())) {
			continue
		}
		up, err := r.d.Cloud.Droplets(ctx, t.Name())
		if err != nil {
			return "", err
		}
		if len(up) > 0 {
			return fmt.Sprintf("the serving trial %s is up: its daemon lands and reviews the same repositories, so stop it first (`ci-box stop --name %s`)", t.Name(), t.Name()), nil
		}
	}
	return "", nil
}

// sayServing says, before anything is made, what a serving trial's daemon will do.
func (r *run) sayServing() {
	if !r.o.Serve {
		return
	}
	f := r.d.Box.Central
	var lands, reviews []string
	for _, p := range f.Products {
		lands = append(lands, p.Repo)
	}
	for _, repo := range f.Review.Repos {
		reviews = append(reviews, repo.Name)
	}
	r.say("This trial serves: its daemon lands pull requests of %s and answers reviews for %s, and runs their schedules (full suite, checks, map caretaker).",
		strings.Join(lands, ", "), strings.Join(reviews, ", "))
	var keeps []string
	for _, c := range f.Caretakers {
		keeps = append(keeps, c.Repo)
	}
	if len(keeps) > 0 {
		r.say("It also runs the map caretaker of %s and approves its pull requests.", strings.Join(keeps, ", "))
	}
	r.say("No other daemon may serve them while it is up: this computer sees no live central Droplet, and can see no daemon anywhere else.")
}

// centralServes is why a trial product box does not fit the trial central Droplet at ip: the two serve, or neither does.
func (r *run) centralServes(ctx context.Context, central, ip string) (refusal string, err error) {
	if !r.trial {
		return "", nil
	}
	res, err := r.d.SSH.Run(ctx, ip, "test -e "+remote.Quote(cibox.ServingMark), nil, sshLimit)
	if err != nil || (res.Code != 0 && res.Code != 1) {
		return "", fmt.Errorf("could not ask %s whether it serves (exit %d): %v", central, res.Code, err)
	}
	switch serves := res.Code == 0; {
	case serves && !r.o.Serve:
		return fmt.Sprintf("the trial central Droplet %s serves: give --serve, so its daemon's jobs find the product's clone", central), nil
	case !serves && r.o.Serve:
		return fmt.Sprintf("the trial central Droplet %s was not started with --serve, so its daemon runs no job", central), nil
	}
	return "", nil
}

// markServing puts the box's mark there before its first set-up.
func (r *run) markServing(ctx context.Context) error {
	if !r.o.Serve {
		return nil
	}
	return r.put(ctx, cibox.ServingMark, []byte("This trial serves: its set-ups enable what a live box runs.\n"), 0o644)
}
