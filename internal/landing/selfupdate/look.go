package selfupdate

import (
	"context"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// findMoves looks at each project whose target branch has a tip the copy is not at and that has not failed. It reads
// only the refreshed tracking ref of the target, never a local branch of the copy, so a commit the copy holds ahead of
// its origin is never moved to.
func (u *Updater) findMoves(ctx context.Context) []move {
	failed := u.failedTips()
	var moves []move
	for _, p := range u.Projects {
		if p.target() == "" {
			continue
		}
		if mv := u.look(ctx, p, failed); mv != nil {
			moves = append(moves, *mv)
		}
	}
	return moves
}

func (u *Updater) look(ctx context.Context, p Project, failed map[string]bool) *move {
	target := p.target()
	ref := "refs/remotes/origin/" + target
	if fresh, text := landing.RefreshTarget(ctx, u.git, p.Checkout, target); !fresh {
		u.say("could not fetch %s of %s: %s; no move is made from the older ref", target, p.Repo, why(text))
		return nil
	}
	code, tip := u.git(ctx, p.Checkout, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if code != 0 {
		return nil
	}
	old := u.head(ctx, p)
	if tip == old || failedIn(failed, p.Repo, tip) {
		return nil
	}
	return &move{project: p, tip: tip, old: old}
}

// findRelease is the Factory release the host's choice allows when it is newer than the one the daemon runs, "" when it
// is not, was refused before or cannot be read. It asks no install: the answer is the package repository's tag list and
// its range file.
func (u *Updater) findRelease(ctx context.Context) string {
	if u.Newest == nil {
		return ""
	}
	tag, err := u.Newest(ctx)
	if err != nil {
		u.say("could not look for a newer Factory release: %s", why(err.Error()))
		return ""
	}
	rec := u.readRecord()
	if rec.PackageFailure != nil && rec.PackageFailure.Package == tag {
		return ""
	}
	running := str(rec.Package)
	if running == "" {
		running = u.placedFirst()
	}
	if tag == "" || running != "" && atLeast(running, tag) {
		return ""
	}
	return tag
}

// atLeast says whether release a is the same as or above release b.
func atLeast(a, b string) bool {
	req, err := agentconf.ParseRequirement(">=" + b)
	return err == nil && req.Matches(a)
}
