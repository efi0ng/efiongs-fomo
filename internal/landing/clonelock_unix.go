//go:build !windows

package landing

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockClone takes the file's lock without waiting: shared, or exclusive.
func lockClone(f *os.File, exclusive bool) bool {
	how := unix.LOCK_SH
	if exclusive {
		how = unix.LOCK_EX
	}
	return unix.Flock(int(f.Fd()), how|unix.LOCK_NB) == nil
}

func unlockClone(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
