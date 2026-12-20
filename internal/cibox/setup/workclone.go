package setup

import (
	"fmt"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// launcherPath is the release's own launcher, which the project's set-up script placed with the Factory's package.
func (l layout) launcherPath() string { return path.Join(l.Folders.App, launcher.BinDir, "fomo") }

// ensureWorkClone makes the landing's clone, as the daemon's user: its loop never clones, since a clone cannot finish in its 30 seconds. A trial box has no
// clone from GitHub to make. Said, not fatal: a landing makes it when it is missing.
func (r *run) ensureWorkClone() {
	work := r.box.Folders.Work
	if r.opt.Trial {
		return
	}
	if code, _ := r.h.Run([]string{"test", "-d", path.Join(work, ".git")}); code == 0 {
		return
	}
	argv := r.l.asCI("git", "clone", "-q", "-c", "user.name="+r.box.Landing.BotName, "-c", "user.email="+r.box.Landing.BotEmail, "-c", "core.sshCommand="+r.l.sshCommand(), r.box.Droplet.Repo, work)
	if code, out := r.h.Run(argv); code != 0 {
		r.h.Say(fmt.Sprintf("provision: the landing clone %s was not made (%s); a landing makes it", work, oneLine(out, 200)))
	}
}

// warmToolCache puts every tool the daemon's file names in the daemon user's cache at the pin: the daemon reads that cache and never downloads (its loop
// waits at most 30 seconds on anything). The launcher fetches and checks a tool the first time it runs it; every set-up does it, which covers a pin that
// moved with a self-update. Said, not fatal.
func (r *run) warmToolCache() {
	var failed []string
	for _, tool := range r.box.Daemon.Tools {
		if code, out := r.h.Run(r.l.asCI(r.l.launcherPath(), tool, "--version")); code != 0 {
			failed = append(failed, tool+": "+oneLine(out, 200))
		}
	}
	if len(failed) > 0 {
		r.h.Say(fmt.Sprintf("provision: the pinned tools are not in %s's cache (%s); the daemon's sweeps and the bucket wait for the next run", r.l.ci(), strings.Join(failed, "; ")))
	}
}
