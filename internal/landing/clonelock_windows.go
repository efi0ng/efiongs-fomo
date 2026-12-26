package landing

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockClone takes the file's lock without waiting: shared, or exclusive.
func lockClone(f *os.File, exclusive bool) bool {
	var flags uint32 = windows.LOCKFILE_FAIL_IMMEDIATELY
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	var overlapped windows.Overlapped
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &overlapped) == nil
}

func unlockClone(f *os.File) {
	var overlapped windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &overlapped)
}
