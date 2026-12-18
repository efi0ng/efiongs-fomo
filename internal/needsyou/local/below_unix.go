//go:build !windows

package local

// below is empty: here a launcher replaces itself with the harness (startproc), so the foreground process is the harness.
func below(int) []int { return nil }
