package devpod

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

const (
	// A download that has not started within the first, or not finished within the second, is given up (owner, 2026-12-27).
	downloadStartSeconds  = 30
	downloadFinishSeconds = 180
	// podNodeBin is the folder of the pod image's node and npm.
	podNodeBin = "/opt/node24/bin"
)

//go:embed harnessupdate.sh
var harnessUpdate string

// harnessUpdateScript is harnessupdate.sh with its variables; start and limit are its two limits in seconds.
func harnessUpdateScript(tools, node string, tool pins.Tool, start, limit int) string {
	return fmt.Sprintf("tools=%s\nnode=%s\nharness=%s\npackage=%s\nwant=%s\nstart=%d\nlimit=%d\n",
		podssh.Quote(tools), podssh.Quote(node), podssh.Quote(tool.Name), podssh.Quote(tool.Npm), podssh.Quote(tool.Version), start, limit) + harnessUpdate
}

// pinHarness brings the session's harness to the version this release pins, an older one too. Whatever goes wrong leaves
// the pod on the version it has, with a line in the result; only a pod that cannot be used fails the stage.
func (b *bringing) pinHarness(ctx context.Context) error {
	tools, err := pins.All()
	if err != nil {
		return b.fail("%v", err)
	}
	for _, tool := range tools {
		if tool.Name != b.q.Harness {
			continue
		}
		limit := b.limit(downloadFinishSeconds)
		script := harnessUpdateScript(ToolsDir, podNodeBin, tool, downloadStartSeconds, limit)
		var out bytes.Buffer
		// the minute more is for reading the two versions
		rc, err := b.d.Dial(AsPool, b.access()).Exec(ctx, b.asWork(script, b.limit(limit+60)), nil, &out)
		switch {
		case err != nil:
			return b.fail("the pod could not be used for the harness update (%v)", err)
		case rc != 0:
			b.warn("warning: %s was not updated to the pinned %s, the pod keeps the version it has: the update ended with exit %d: %s",
				tool.Name, tool.Version, rc, strings.Join(strings.Fields(tailLines(out.String(), 3)), " "))
		default:
			b.read(out.String())
		}
	}
	return nil
}
