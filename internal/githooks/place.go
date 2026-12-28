package githooks

import (
	"fmt"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// installer is the tool that places the Factory's files in a checkout.
const installer = "fomo-agents"

// place puts the Factory's files in the worktree git ran in, when its factory.toml asks for them. git has done its work
// by now, so any trouble is one warning.
func place(dir string, m Machine, out *eventWriter) {
	c, err := repo.Locate(dir)
	if err != nil {
		out.say("warning: nothing is placed: %v", err)
		return
	}
	wanted, err := hasAgents(c.Worktree)
	if err != nil {
		out.say("warning: nothing is placed: %v", err)
		return
	}
	if !wanted {
		return
	}
	pinned := filepath.Join(c.Main, launcher.BinDir, launcher.Name(m.GOOS))
	env := repo.Environ()
	err = out.program(c.Worktree, env, []string{pinned, installer, "install", c.Worktree})
	if err == nil {
		return
	}
	// A pinned fomo-agents too old to read the package's newest release in range cannot place it; the newest can.
	out.say("the pinned %s failed (%v); trying the newest suite's", installer, err)
	newest, err := newestInstaller(m)
	if err == nil {
		err = out.program(c.Worktree, env, []string{newest, "install", c.Worktree})
	}
	if err != nil {
		out.say("warning: the Factory's files are not placed: %v; run: \"%s\" %s install \"%s\"", err, pinned, installer, c.Worktree)
	}
}

// newestInstaller is the newest suite's installer, in the cache and checked against that suite's manifest.
func newestInstaller(m Machine) (string, error) {
	suite, _, err := m.Releases.Manifest("latest")
	if err != nil {
		return "", err
	}
	key, ok := launcher.PlatformKey(m.GOOS, m.GOARCH)
	if !ok {
		return "", fmt.Errorf("no tool binaries for %s %s", m.GOOS, m.GOARCH)
	}
	cache, err := launcher.CacheRoot(m.Getenv, m.GOOS, m.Home)
	if err != nil {
		return "", err
	}
	return m.Releases.Ensure(suite, installer, cache, key)
}
