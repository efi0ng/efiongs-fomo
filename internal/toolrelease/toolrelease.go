// Package toolrelease downloads a tool's binary from the suite's release, checked against that release's manifest, and
// reads one from a local folder (a build not yet released). dev-pod and review place tools on a pod with it.
package toolrelease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// DefaultReleases is where the suite's releases are downloaded from.
const DefaultReleases = "https://github.com/efi0ng/efiongs-fomo/releases"

const maxDownload = 256 << 20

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

// NoteLocalTool is the line that names a tool placed from a folder.
func NoteLocalTool(tool, dir, sha string) string {
	return fmt.Sprintf("note: %s placed from %s (sha256 %s), not from the release", tool, dir, sha)
}

// ReleaseFile is one tool's binary in the suite's release for a platform: its sha256 as the release's manifest vouches for it,
// and the download of it, which refuses any bytes with another sha256. Reading the manifest costs one small request; the binary
// is downloaded only by Fetch, so a caller that holds a file with that sha256 downloads nothing.
type ReleaseFile struct {
	SHA256 string
	Fetch  func(ctx context.Context) ([]byte, error)
}

// ToolFile reads the suite's release manifest and names the binary of the tool for the platform. A local build has no release.
func ToolFile(ctx context.Context, c *http.Client, base, suite, platform, tool string) (ReleaseFile, error) {
	if suite == "" || suite == "(devel)" {
		return ReleaseFile{}, errors.New("this dev-pod is a local build (devel), so it has no release to download " + tool + " from")
	}
	dir := strings.TrimSuffix(base, "/") + "/download/" + suite + "/"
	raw, err := getURL(ctx, c, dir+"manifest.json")
	if err != nil {
		return ReleaseFile{}, err
	}
	m, err := manifest.Read(strings.NewReader(string(raw)))
	if err != nil {
		return ReleaseFile{}, fmt.Errorf("%smanifest.json is not a suite manifest (%v)", dir, err)
	}
	entry, ok := m.Tools[tool]
	if !ok {
		return ReleaseFile{}, fmt.Errorf("suite %s has no %s", suite, tool)
	}
	file, ok := entry.Files[platform]
	if !ok {
		return ReleaseFile{}, fmt.Errorf("suite %s has no %s binary for the pod's platform %q", suite, tool, platform)
	}
	return ReleaseFile{SHA256: file.SHA256, Fetch: func(ctx context.Context) ([]byte, error) {
		data, err := getURL(ctx, c, dir+file.Name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != file.SHA256 {
			return nil, fmt.Errorf("refused %s%s: its sha256 is %s, the manifest says %s", dir, file.Name, got, file.SHA256)
		}
		return data, nil
	}}, nil
}

// DownloadTool is the binary of the named tool for the platform in the suite's release: the release's manifest is read first
// and the binary is refused unless its sha256 is the manifest's. A local build has no release to download from.
func DownloadTool(ctx context.Context, c *http.Client, base, suite, platform, tool string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	f, err := ToolFile(ctx, c, base, suite, platform, tool)
	if err != nil {
		return nil, err
	}
	return f.Fetch(ctx)
}

func getURL(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not download %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxDownload))
}
