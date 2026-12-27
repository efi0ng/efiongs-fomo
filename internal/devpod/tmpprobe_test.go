package devpod_test

import (
	"os"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// TEMPORARY: writes the update script and the launcher's path lines for the probe in the base image.
func TestTmpProbe(t *testing.T) {
	dir := os.Getenv("TMP_PROBE")
	if dir == "" {
		t.Skip()
	}
	tools, err := pins.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name == "opencode" {
			write(t, dir+"/update.sh", devpod.HarnessUpdateScript(devpod.ToolsDir, "/opt/node24/bin", tool, 30, 180))
		}
	}
	write(t, dir+"/path.sh", session.PathLines(session.LauncherSettings{ToolsDir: session.ToolsDir}))
}
