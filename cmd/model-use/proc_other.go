//go:build !linux

package main

// processRuns is false off Linux: the process names are read from /proc, which other systems lack.
func processRuns(string) bool { return false }
