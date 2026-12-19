package main

import (
	"context"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/reviewdesk"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

// newDesk is the review desk of a daemon file's [reviews] table: each repository has its own client of the App named for
// it. Nil when the file has no table. The update's guard is the daemon's, one for the whole daemon.
func newDesk(file daemon.File, service daemon.JobService, up *selfupdate.Updater, every time.Duration, say func(string)) *reviewdesk.Desk {
	r := file.Host.Reviews
	if r == nil {
		return nil
	}
	var tests []string
	for _, e := range file.Host.Projects {
		tests = append(tests, e.JobKind)
	}
	d := reviewdesk.New(reviewdesk.Repos(r), service, r.Kind, tests, every)
	d.Marks = r.Marks
	d.Say = func(line string) { say("review desk: " + line) }
	if up != nil {
		d.Hold = up.Guard
	}
	return d
}

// runDesk is the supervisor's desk: verified, then passing until the daemon is asked to stop.
func runDesk(d *reviewdesk.Desk) func(ctx context.Context, once bool, stopping func() bool, ready func(bool)) {
	return func(ctx context.Context, once bool, stopping func() bool, ready func(bool)) {
		d.Stopping = stopping
		if !d.Verify(ctx) {
			d.Say("no repository can be answered, so the desk does not run")
			ready(false)
			return
		}
		ready(true)
		d.Run(ctx, once)
	}
}

// deskCheck is `landing daemon check`'s view of a file's desk: nothing is written.
func deskCheck(ctx context.Context, f daemon.File) ([]string, bool) {
	d := newDesk(f, nil, nil, 0, func(string) {})
	return d.Describe(ctx)
}
