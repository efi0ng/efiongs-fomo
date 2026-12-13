package agentproject

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Lock is an exclusive lock on a file. The operating system drops it when the process ends, so a run that was killed
// never blocks the next one.
type Lock struct{ f *os.File }

// AcquireLock takes the lock on path (created when missing), waiting up to wait for another run to let go.
func AcquireLock(path string, wait time.Duration) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return &Lock{f}, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("another fomo-agents run holds %s", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Release lets go of the lock.
func (l *Lock) Release() { l.f.Close() }
