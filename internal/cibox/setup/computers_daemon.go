package setup

import (
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	landingdaemon "github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// The landing daemon around a push. It ends with exit 0 on a stop, so systemd does not start it again: whoever held it
// has to, and a timer does when a push died before it could.

// holdMark is what the daemon's stop file holds when a push made it: another's request is left alone.
const holdMark = "box push\n"

const (
	holdWait   = 2 * time.Minute
	holdPause  = 5 * time.Second
	settleWait = 5 * time.Second
	// settleLooks is how often a restart looks for its services before it says one does not stay up.
	settleLooks = 8
	startTries  = 3
	// holdLimit is after how long the timer releases a hold its push left behind.
	holdLimit = "30min"
)

func (l layout) stopFile() string { return path.Join(l.Folders.Daemon, landingdaemon.StopName) }

// hasDaemon is whether the box has the landing daemon's service: a plain trial box, or one not set up whole, has none.
func (l layout) hasDaemon(h Host) (bool, error) {
	_, found, err := read(h, l.unit(l.Services.Daemon))
	return found, err
}

func active(h Host, service string) bool {
	code, _ := h.Run([]string{systemctl, "is-active", "--quiet", service + ".service"})
	return code == 0
}

// pushMark is whether the daemon is held by a push; another stop's request is an error.
func (l layout) pushMark(h Host) (bool, error) {
	was, found, err := read(h, l.stopFile())
	if err != nil || !found {
		return false, err
	}
	if string(was) != holdMark {
		return false, fmt.Errorf("a stop of this box is under way (%s)", l.stopFile())
	}
	return true, nil
}

// holdDaemon asks the landing daemon to start nothing more and waits until it has ended. When it does not end in time, or
// another stop is under way, the daemon is left to run and the error says so. A push's mark already there is a dead
// push's, as this one holds the lock.
func holdDaemon(box *cibox.Box, h Host) error {
	l := layout{box}
	has, err := l.hasDaemon(h)
	if err != nil || !has {
		return err
	}
	if _, err := l.pushMark(h); err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	// The timer first: with no way to end the hold by itself, there is no hold.
	code, _ := h.Run([]string{"systemd-run", "--quiet", "--collect", "--on-active=" + holdLimit, "--setenv=HOME=/root",
		"/bin/sh", "-c", box.ComputersLine("release")})
	if code != 0 {
		return errors.New("the timer that ends a hold could not be set; nothing was changed")
	}
	if err := h.Write(l.stopFile(), []byte(holdMark), Spec{Owner: l.ci(), Group: l.ci(), Mode: 0o644}); err != nil {
		return errors.New("the landing daemon could not be asked to wait; nothing was changed")
	}
	for until := h.Now().Add(holdWait); active(h, box.Services.Daemon); h.Sleep(holdPause) {
		if !h.Now().Before(until) {
			return errors.Join(errors.New("the landing daemon is still finishing a job; nothing was changed, try again when it is done"), startDaemon(box, h))
		}
	}
	return nil
}

// startDaemon takes back a push's own request and starts the landing daemon, a few times when it does not stay up. It
// says that the daemon runs.
func startDaemon(box *cibox.Box, h Host) error {
	l := layout{box}
	has, err := l.hasDaemon(h)
	if err != nil {
		return err
	}
	if !has {
		h.Say("this box has no landing daemon")
		return nil
	}
	held, err := l.pushMark(h)
	if err != nil {
		return fmt.Errorf("%w: the landing daemon is left as it is", err)
	}
	if held {
		if err := sh(h, "rm", "-f", l.stopFile()); err != nil {
			return fmt.Errorf("the landing daemon is NOT running: remove %s and run `systemctl start %s` on the box", l.stopFile(), box.Services.Daemon)
		}
	}
	for range startTries {
		code, _ := h.Run([]string{systemctl, "start", box.Services.Daemon + ".service"})
		h.Sleep(settleWait) // one that fails as it starts is still "active" at once
		if code == 0 && active(h, box.Services.Daemon) {
			h.Say("the landing daemon runs")
			return nil
		}
	}
	return fmt.Errorf("the landing daemon is NOT running: run `systemctl start %s` on the box, `journalctl -u %s` says why", box.Services.Daemon, box.Services.Daemon)
}

// ReleaseDaemon starts a daemon a push left held. With no push's mark it only says whether the daemon runs, so a late
// timer starts nothing somebody stopped on purpose.
func ReleaseDaemon(box *cibox.Box, h Host) error {
	l := layout{box}
	has, err := l.hasDaemon(h)
	if err != nil {
		return err
	}
	if !has {
		h.Say("this box has no landing daemon")
		return nil
	}
	held, err := l.pushMark(h)
	switch {
	case err != nil:
		return fmt.Errorf("%w: the landing daemon is left as it is", err)
	case held:
		return startDaemon(box, h)
	case active(h, box.Services.Daemon):
		h.Say("the landing daemon runs")
		return nil
	}
	return fmt.Errorf("the landing daemon is NOT running, and no push holds it: `journalctl -u %s` on the box says why", box.Services.Daemon)
}
