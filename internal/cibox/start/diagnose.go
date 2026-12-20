package start

import (
	"context"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

const (
	provisionJournalLines = 30
	unitJournalLines      = 15
)

// poolUnits are the services the pool's start brings up.
func poolUnits(box *cibox.Box) []string {
	s := box.Services
	return []string{s.Broker, s.Pool, s.Cistore, s.Jobs, s.NeedsYou}
}

// showProvisionJournal says the end of the provisioning service's journal: what the box says about a failed set-up under it. The diagnosis never
// replaces the error being returned, so its own failure is one line.
func (r *run) showProvisionJournal(ctx context.Context) {
	r.journal(ctx, r.d.Box.Services.Provision+".service", provisionJournalLines)
}

// showUnits says, for each unit that is not active, its state, result and exit status and the end of its journal.
func (r *run) showUnits(ctx context.Context, units []string) {
	for _, unit := range units {
		res, err := r.d.SSH.Run(ctx, r.ip, "systemctl show -p ActiveState -p Result -p ExecMainStatus "+remote.Quote(unit), nil, sshLimit)
		if _, err = remote.Check("look at "+unit, res, err); err != nil {
			r.say("could not look at %s: %v", unit, err)
			continue
		}
		props := map[string]string{}
		for _, l := range splitLines(res.Output) {
			if k, v, ok := strings.Cut(l, "="); ok {
				props[k] = v
			}
		}
		if props["ActiveState"] == "active" {
			continue
		}
		r.say("%s: %s/%s (exit %s)", unit, props["ActiveState"], props["Result"], props["ExecMainStatus"])
		r.journal(ctx, unit, unitJournalLines)
	}
}

func (r *run) journal(ctx context.Context, unit string, lines int) {
	command := "journalctl -u " + remote.Quote(unit) + " -n " + strconv.Itoa(lines) + " --no-pager -o cat"
	res, err := r.d.SSH.Run(ctx, r.ip, command, nil, sshLimit)
	if _, err = remote.Check("read the journal of "+unit, res, err); err != nil {
		r.say("could not read the journal of %s: %v", unit, err)
		return
	}
	r.showTail(res.Output)
}
