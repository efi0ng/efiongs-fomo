package devpod

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// PodTools are the tools `up` places on a pod from the suite's release; --pod-tools may replace each with a file of a folder.
var PodTools = []string{loginTool, agentsTool, usageTool}

// LocalTool reads the file of a --pod-tools folder: found is false when the folder holds no such file. The sum is its sha256,
// which the note names, as the release's manifest would vouch for a downloaded one.
func LocalTool(dir, file string) (data []byte, sha string, found bool, err error) {
	data, err = os.ReadFile(filepath.Join(dir, file))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, fmt.Errorf("%s in %s cannot be read: %w", file, dir, err)
	}
	h := sha256.Sum256(data)
	return data, hex.EncodeToString(h[:]), true, nil
}

// CheckToolsDir refuses a --pod-tools folder that is missing or holds none of the files, before anything is rented.
func CheckToolsDir(dir string, files ...string) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("--pod-tools %s is not a folder", dir)
	}
	for _, f := range files {
		if st, err := os.Stat(filepath.Join(dir, f)); err == nil && st.Mode().IsRegular() {
			return nil
		}
	}
	return fmt.Errorf("--pod-tools %s holds none of the tools (%v)", dir, files)
}

// NoteLocalTool is the line that names a tool placed from a folder.
func NoteLocalTool(tool, dir, sha string) string {
	return fmt.Sprintf("note: %s placed from %s (sha256 %s), not from the release", tool, dir, sha)
}
