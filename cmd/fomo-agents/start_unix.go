//go:build !windows

package main

import "syscall"

// startHarness replaces this process with the harness: same process id, same terminal, and the harness's exit status
// is the one the caller sees. It returns only when the program could not be started.
func startHarness(program string, args, environ []string) (int, error) {
	return 0, syscall.Exec(program, append([]string{program}, args...), environ)
}
