//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// ignoreStops makes the reporter outlive its terminal: only the closing of its input ends it.
func ignoreStops() {
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
}
