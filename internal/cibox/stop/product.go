package stop

import (
	"context"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// busy is whether the box runs what a stop without --force must not end: a landing, on a product box any job.
func (r *run) busy(ctx context.Context, ip string) landing {
	if r.product {
		return r.jobState(ctx, ip)
	}
	return r.landingState(ctx, ip)
}

// jobState is whether a product box's job service runs a job. A service that is not running runs none (stopping it ends
// its jobs), as on a box still without its broker logins; one that runs and does not answer, or a box that does not, is
// unknown.
func (r *run) jobState(ctx context.Context, ip string) landing {
	res, err := r.d.SSH.Run(ctx, ip, "systemctl is-active "+remote.Quote(r.d.Box.Services.Jobs), nil, sshLimit)
	if err != nil {
		return landingUnknown
	}
	if state := strings.TrimSpace(res.Output); state == "inactive" || state == "failed" {
		return landingIdle
	}
	reply, why := r.jobsAsk(ctx, ip, "list")
	switch {
	case why != "":
		return landingUnknown
	case len(running(reply)) > 0:
		return landingRunning
	}
	return landingIdle
}
