package agentproject

import (
	"os"
	"path/filepath"
	"strings"
)

// RunningFile names the note of the Factory package release a program runs, beside Dir in a checkout's root: the landing
// daemon writes it for each release copy it follows. The placed record says what the copy holds, which an update under way
// or a refused candidate makes a release the daemon does not run; this says what the daemon runs, so the pods it rents take
// that one. It matches the exclude line /.fomo.*, and the swap of .fomo never touches it.
const RunningFile = ".fomo.running"

// NoteRunning records the release the program of a checkout runs.
func NoteRunning(root, pkg string) error {
	path := filepath.Join(root, RunningFile)
	if cur, ok := os.ReadFile(path); ok == nil && strings.TrimSpace(string(cur)) == pkg {
		return nil
	}
	return os.WriteFile(path, []byte(pkg+"\n"), 0o644)
}

// Running is the release the program of a checkout runs, "" when no note says.
func Running(root string) string {
	data, err := os.ReadFile(filepath.Join(root, RunningFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
