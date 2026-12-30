package audit

import (
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// boxed puts the rig's audit behind a product box that is silent while *silent is true, across restarts too.
func (r *rig) boxed(silent *bool) (restart func()) {
	seam := func() {
		r.task.Unavailable = func() string {
			if *silent {
				return daemon.BoxSilent
			}
			return ""
		}
	}
	seam()
	return func() { r.restart(); seam() }
}

func (r *rig) claims() (n int) {
	for key := range r.store.objects {
		if strings.HasPrefix(key, "sweep-days/") {
			n++
		}
	}
	return n
}

// later is a pass far enough on for GitHub, the tracker and the records to be read again.
func (r *rig) later() {
	r.now = r.now.Add(Recheck)
	r.tick()
}

func TestASilentBoxStartsAndFilesNothingUntilAnAuditHasRunAgain(t *testing.T) {
	r := newRig(t)
	silent := false
	restart := r.boxed(&silent)
	r.run(1, nil)

	silent = true
	for n := 2; n <= 45; n++ {
		if n == 20 || n == 40 {
			restart()
		}
		r.at(n, 3, 0)
		r.tick()
	}
	if len(r.jobs.ids) != 1 || r.claims() != 1 || len(r.tracker.created) != 0 || !slices.Equal(r.store.results(), []string{"failed", "refused"}) {
		t.Fatalf("silent: jobs %v, %d claims, issues %v, records %v", r.jobs.ids, r.claims(), r.tracker.titles(), r.store.results())
	}

	silent = false
	restart()
	r.at(45, 3, 1)
	r.tick()
	if len(r.jobs.ids) != 2 || r.jobs.ids[1] != jobID(45) || len(r.tracker.created) != 0 {
		t.Fatalf("answering again: jobs %v, issues %v", r.jobs.ids, r.tracker.titles())
	}
	r.later()
	if len(r.tracker.created) != 0 {
		t.Fatalf("while the audit runs: issues %v", r.tracker.titles())
	}
	r.finish(45, nil)
	r.later()
	if !slices.Contains(r.tracker.titles(), "Map caretaker has had no good run for 30 days") {
		t.Fatalf("a broken audit is not reported: issues %v, records %v", r.tracker.titles(), r.store.results())
	}
}

func TestASilentBoxClosesNoPullRequestAndAnAuditGoingOnIsRecorded(t *testing.T) {
	r := newRig(t)
	silent := false
	r.boxed(&silent)
	r.at(1, 3, 0)
	r.tick()
	silent = true
	r.finish(1, &Answer{Result: pass(1)})
	if !slices.Equal(r.store.results(), []string{"ok"}) {
		t.Fatalf("the audit that ran: %v", r.store.results())
	}

	conflicting := false
	r.forge.pulls = []Pull{{Number: 1, Branch: "wip/audit-20261219", Head: "abc123", Mergeable: &conflicting}}
	r.later()
	if len(r.forge.closed) != 0 || !slices.Equal(r.store.results(), []string{"ok"}) {
		t.Fatalf("silent: closed %v, records %v", r.forge.closed, r.store.results())
	}
	silent = false
	r.later()
	if len(r.forge.closed) != 1 {
		t.Fatalf("answering: closed %v, said %v", r.forge.closed, r.said)
	}
}
