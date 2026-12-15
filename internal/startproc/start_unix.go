//go:build !windows

// Package startproc starts the program a launcher stands for: on Mac and Linux it replaces the launcher, on Windows it
// runs it as a child the launcher waits for. fomo-agents starts a harness this way and fomo starts a tool.
package startproc

import "syscall"

// Start replaces this process with the program: same process id, same terminal, and the program's exit status
// is the one the caller sees. It returns only when the program could not be started.
func Start(program string, args, environ []string) (int, error) {
	return 0, syscall.Exec(program, append([]string{program}, args...), environ)
}
