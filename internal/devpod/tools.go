package devpod

import (
	"fmt"
	"os"
	"path/filepath"
)

// PodTools are the tools `up` places on a pod from the suite's release; --pod-tools may replace each with a file of a folder.
var PodTools = []string{loginTool, agentsTool, usageTool}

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
