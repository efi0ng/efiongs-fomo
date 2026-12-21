package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/toolrelease"
)

const usageToolName = "model-use"

// usageTool is the linux-amd64 model-use the pod gets, from the suite's release (its sha256 checked against the
// release's manifest) or, with --pod-tools, from that folder: it reads an OpenCode pass's database there. Failing to get
// it is never a reason not to review: the review then has no reading of the pass's own and says so.
func usageTool(ctx context.Context, q request, errs io.Writer) []byte {
	if q.podTools != "" {
		data, sha, found, err := toolrelease.LocalTool(q.podTools, usageToolName)
		if err == nil && found {
			fmt.Fprintln(errs, toolrelease.NoteLocalTool(usageToolName, q.podTools, sha))
			return data
		}
		if err != nil {
			fmt.Fprintf(errs, "review: %v: the passes' spend is not read from the pod\n", err)
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, err := toolrelease.DownloadTool(ctx, http.DefaultClient, toolrelease.DefaultReleases, suiteVersion(), "linux-amd64", usageToolName)
	if err != nil {
		fmt.Fprintf(errs, "review: %s was not downloaded (%v): the passes' spend is not read from the pod\n", usageToolName, err)
		return nil
	}
	return data
}

func suiteVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
