//go:build linux

package main

import (
	"os"
	"strings"
	"syscall"
)

// processRuns is whether a process of this user has the kernel name `name` (Linux only; elsewhere nothing is known and the answer is false).
func processRuns(name string) bool {
	if name == "" {
		return false
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		folder := "/proc/" + entry.Name()
		info, err := os.Stat(folder)
		if err != nil || !entry.IsDir() || !isDigits(entry.Name()) {
			continue
		}
		owner, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(owner.Uid) != os.Getuid() {
			continue
		}
		if comm, err := os.ReadFile(folder + "/comm"); err == nil && strings.TrimSpace(string(comm)) == name {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
