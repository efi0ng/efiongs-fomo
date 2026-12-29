// Package update is `ci-box self-update`, which a product box's timer runs as the daemon's user: with no daemon on the
// box, it brings the Factory release the host's choice allows, only while the job service runs no job.
package update

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

// Deps is everything outside the update's own decisions.
type Deps struct {
	// Newest is the highest Factory release this host's choice allows.
	Newest func(ctx context.Context) (string, error)
	Jobs   jobList
	// Exec runs a command in dir: its exit code and output.
	Exec func(ctx context.Context, dir string, argv ...string) (int, string)
	Now  func() time.Time
	Say  func(string)
}

type jobList interface {
	Running(ctx context.Context) ([]daemon.Job, error)
}

// besidesTheAsk is the job service less the job by which the central daemon asks for this update: it may still be listed
// as it ends, and its work is done once this has started.
type besidesTheAsk struct{ jobList }

func (j besidesTheAsk) Running(ctx context.Context) ([]daemon.Job, error) {
	running, err := j.jobList.Running(ctx)
	// Any box's kind: this one's name is not read here, and its service lists only its own jobs.
	return slices.DeleteFunc(slices.Clone(running), func(job daemon.Job) bool { return strings.HasPrefix(job.Kind, boxjob.UpdateKind("")) }), err
}

// Run is one look, and the update when one is due: the install in the Factory's folder, then the provisioning service,
// which runs the product's script and the set-up of that release. A release whose set-up fails is taken back, set up
// again and not tried again. What happened is said and kept in the box's tools.json, which `status` reads; the error is
// only that the record could not be kept.
func Run(ctx context.Context, box *cibox.Box, d Deps) error {
	u := &selfupdate.Updater{
		Dir: box.Folders.Daemon, Release: box.Folders.App, Setup: []string{"sudo", "-n", "/usr/bin/systemctl", "start", box.Services.Provision + ".service"},
		Newest: d.Newest, Jobs: besidesTheAsk{d.Jobs}, Exec: d.Exec, Now: d.Now, Say: d.Say, Limits: selfupdate.DefaultLimits,
	}
	if err := u.Begin(ctx); err != nil { // the release the box is on goes in the record before anything moves
		return err
	}
	_, err := u.Update(ctx, false)
	return err
}
