package local

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// WatchEvery is how often watch looks at the sessions.
const WatchEvery = 10 * time.Second

// ExecutableReplaced returns a check that is true once the file at path is no longer the one it was when this was called:
// install puts a new binary in its place (on Windows after moving the running one aside), and a watch that kept going would
// run the old code for good. A file that is missing is taken as replaced only when it is missing on two checks in a row,
// so the moment of an install does not end a watch that the new file would have kept. A path that cannot be read at the
// start gives a check that is never true.
func ExecutableReplaced(path string) func() bool {
	first, err := os.Stat(path)
	if err != nil {
		return func() bool { return false }
	}
	missed := false
	return func() bool {
		now, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				was := missed
				missed = true
				return was
			}
			return false
		}
		missed = false
		return !os.SameFile(first, now)
	}
}

// Watch runs Sync every interval until ctx ends or replaced (when not nil) says the program was replaced, one at a time (callers hold the watch lock). A run's typing goes on in
// the background, so a draft that holds `hc send` for up to a minute does not hold up the list; a typing still going
// when the next run comes is left alone: the delivery lock would refuse the second one anyway. Watch returns only once a
// running typing has ended, so nothing writes after it. Each merged list goes to out.
func (s *Syncer) Watch(ctx context.Context, interval time.Duration, out func(Merged), replaced func() bool) {
	watch(ctx, interval, s.Sync, s.log(), out, replaced)
}

func watch(ctx context.Context, interval time.Duration, syncOnce func(context.Context) (Merged, func(context.Context), error), log *slog.Logger, out func(Merged), replaced func() bool) {
	var typing atomic.Bool
	var running sync.WaitGroup
	defer running.Wait()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		merged, deliver, err := syncOnce(ctx)
		if err != nil {
			log.Error("sync failed", "err", err)
		} else {
			out(merged)
			if deliver != nil && typing.CompareAndSwap(false, true) {
				running.Add(1)
				go func() {
					defer running.Done()
					defer typing.Store(false)
					deliver(ctx)
				}()
			}
		}
		if replaced != nil && replaced() {
			log.Info("the program was replaced; ending so the next start runs the new one")
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// StartDetached starts this program again with args, outside the process that started it: it goes on when that one
// ends, and when its terminal closes. Its output goes to logPath. It returns the new process's id.
func StartDetached(args []string, logPath string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	cmd := command.New(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	return pid, cmd.Process.Release()
}
