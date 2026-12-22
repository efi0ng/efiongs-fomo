//go:build !linux && !darwin && !windows

package progresslog

// SystemTable has no process table here: the session is "unknown" unless the harness says.
func SystemTable() ProcTable { return nil }
