package setup

import (
	"fmt"
	"path"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// launcherPath is the release's own launcher, placed with the Factory's package.
func (l layout) launcherPath() string { return path.Join(l.Folders.App, launcher.BinDir, "fomo") }

// clone clones repo into dir as the daemon's user, with the landing bot's name, the ssh command of the repository's
// deploy key (none for one read over https) and the settings given, which the clone keeps; one that is there is left.
func (r *run) clone(repo, dir, sshCommand string, settings ...string) (int, string) {
	if code, _ := r.h.Run([]string{"test", "-d", path.Join(dir, ".git")}); code == 0 {
		return 0, ""
	}
	argv := []string{"git", "clone", "-q"}
	own := []string{"user.name=" + r.box.Landing.BotName, "user.email=" + r.box.Landing.BotEmail}
	if sshCommand != "" {
		own = append(own, "core.sshCommand="+sshCommand)
	}
	for _, s := range append(own, settings...) {
		argv = append(argv, "-c", s)
	}
	return r.h.Run(r.l.asCI(append(argv, repo, dir)...))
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
