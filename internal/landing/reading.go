package landing

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// podCheckPath is where the reading command leaves the pinned pod-check on the pod: the pod image does not hold it,
// and the lease reads the pod before the pod's steps run.
const podCheckPath = "/work/bin/pod-check"

// podCheckPlatform is the pod's platform in the release manifest.
const podCheckPlatform = "linux-amd64"

// Reading is the command run on a pod to read how busy its host is: the table's reading_command, else the release's
// pinned pod-check, fetched once, checked against its pinned sha-256, then run with at most the suite's workers. An error means the release pins no
// pod-check, and no pod can be read.
func (e Env) Reading() (string, error) {
	if e.Settings.ReadingCommand != "" {
		return e.Settings.ReadingCommand, nil
	}
	folder := e.Factory
	if folder == "" {
		folder = e.Release
	}
	pin, err := launcher.LoadPin(filepath.Join(folder, launcher.PinFile))
	if err != nil {
		return "", fmt.Errorf("the release pins no pod-check: %v", err)
	}
	file, err := launcher.File(pin, "pod-check", podCheckPlatform)
	if err != nil {
		return "", fmt.Errorf("the release pins no pod-check: %v", err)
	}
	return readingCommand(podCheckPath, launcher.Default().AssetURL(pin.Suite, file.Name), file.SHA256, e.Settings.SuiteWorkers), nil
}

// readingCommand runs the pod-check at file, after fetching it from url when it is not there; a download whose sha-256
// is not sha256 is never kept or run. The reading loads at most workers CPUs; 0 leaves every usable CPU.
func readingCommand(file, url, sha256 string, workers int) string {
	part := file + ".part"
	// The sum is compared as sha256sum prints it: GNU's and the BSDs' share that output, not their check flags.
	fetch := fmt.Sprintf(`mkdir -p %s && curl -fsSL %s -o %s && [ "$(sha256sum %s | cut -d ' ' -f 1)" = %s ] && chmod +x %s && mv %s %s`,
		shQuote(path.Dir(file)), shQuote(url), shQuote(part), shQuote(part), shQuote(sha256), shQuote(part), shQuote(part), shQuote(file))
	read := shQuote(file) + " reading"
	if workers > 0 {
		read += fmt.Sprintf(" --max-workers %d", workers)
	}
	return fmt.Sprintf("{ [ -x %s ] || { %s; } || { rm -f %s; false; }; } && %s", shQuote(file), fetch, shQuote(part), read)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
