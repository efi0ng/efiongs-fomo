//go:build linux

package queue

import (
	"bytes"
	"os"
)

const procComm = "/proc/self/comm"

// IdleName gives the function a Watcher's SetIdle takes: the process shows as `pr-watch` while a watch only waits, which the pod's idle rules list so a
// waiting watch does not count as work. The returned function sets it (true) or restores the original name (false).
// It does nothing where the name cannot be read or written.
func IdleName() func(idle bool) {
	original, err := os.ReadFile(procComm)
	if err != nil {
		return func(bool) {}
	}
	original = bytes.TrimSuffix(original, []byte("\n"))
	current := original
	return func(idle bool) {
		name := original
		if idle {
			name = []byte("pr-watch")
		}
		if !bytes.Equal(name, current) && os.WriteFile(procComm, name, 0o644) == nil {
			current = name
		}
	}
}
