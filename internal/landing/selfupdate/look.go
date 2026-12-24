package selfupdate

import (
	"context"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
)

// findMoves looks at each project whose target branch has a tip the copy is not at and that has not failed. It reads
// only the refreshed tracking ref of the target, never a local branch of the copy, so a commit the copy holds ahead of
// its origin is never moved to.
func (u *Updater) findMoves(ctx context.Context) []move {
	failed := u.failedTips()
	var moves []move
	for _, p := range u.Projects {
		if p.Target == "" {
			continue
		}
		if mv := u.look(ctx, p, failed); mv != nil {
			moves = append(moves, *mv)
		}
	}
	return moves
}

func (u *Updater) look(ctx context.Context, p Project, failed map[string]bool) *move {
	ref := "refs/remotes/origin/" + p.Target
	if code, text := u.git(ctx, p.Checkout, "fetch", "-q", "--no-tags", "origin", "+refs/heads/"+p.Target+":"+ref); code != 0 {
		// A fetch running at the same moment (a job's read of the spend ceiling) may hold the ref's lock and has then
		// updated it itself: the ref is read either way, and a stale one only finds nothing newer.
		u.say("could not fetch %s of %s: %s", p.Target, p.Repo, why(text))
	}
	code, tip := u.git(ctx, p.Checkout, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if code != 0 {
		return nil
	}
	old := u.head(ctx, p)
	if tip == old || failed[tip] {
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
