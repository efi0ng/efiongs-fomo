package devpod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

const (
	// DefaultReleases is where the suite's releases are downloaded from.
	DefaultReleases = "https://github.com/efi0ng/efiongs-fomo/releases"
	agentsTool      = "fomo-agents"
	agentsBinary    = "/usr/local/bin/" + agentsTool
	agentsSeconds   = 300
	maxDownload     = 256 << 20
)

// agents places the workflow package when the project's factory.toml (at the root of its first repository) has an
// [agents] table: it runs after the set-up and the update, so the checkout exists and --latest has updated the harness.
// A project without the table is left exactly as it was. Anything that keeps the package off the pod but not the work
// going is a warning in the result; a failing install fails the stage.
func (b *bringing) agents(ctx context.Context) error {
	file := path.Join(b.c.Repos[0], "factory.toml")
	text, err := b.command(ctx, "reading factory.toml", "[ ! -f "+podssh.Quote(file)+" ] || cat "+podssh.Quote(file), 60)
	if err != nil {
		return err
	}
	harnesses, has, perr := agentsTable(text)
	switch {
	case perr != nil:
		b.warn("warning: factory.toml is not valid TOML (%v): the workflow package was not placed", perr)
		return nil
	case !has:
		return nil
	}
	if len(harnesses) > 0 && !slices.Contains(harnesses, b.q.Harness) {
		b.warn("warning: %s is not one of the harnesses in agents.harnesses of factory.toml (%s): it gets the package's defaults", b.q.Harness, strings.Join(harnesses, ", "))
	}
	if err := b.putTool(ctx); err != nil {
		var refused toolRefused
		if errors.As(err, &refused) {
			b.warn("warning: the workflow package was not placed: %v", err)
			return nil
		}
		return err
	}
	out, err := b.command(ctx, "the workflow package install", agentsBinary+" install --config "+podssh.Quote(file), agentsSeconds)
	b.read(out)
	return err
}

// agentsTable is whether the file has an [agents] table, parsed as TOML so that a comment or a string holding the words
// does not count, and the harnesses the table names.
func agentsTable(text string) (harnesses []string, has bool, err error) {
	var f struct {
		Agents map[string]any `toml:"agents"`
	}
	if _, err := toml.Decode(text, &f); err != nil {
		return nil, false, err
	}
	if f.Agents == nil {
		return nil, false, nil
	}
	list, _ := f.Agents["harnesses"].([]any)
	for _, h := range list {
		if s, ok := h.(string); ok {
			harnesses = append(harnesses, s)
		}
	}
	return harnesses, true, nil
}

// read keeps the install's tag and its warnings and notes, as the tool prints them.
func (b *bringing) read(out string) {
	for _, line := range strings.Split(out, "\n") {
		line = scrub.Text(strings.TrimSpace(line), b.keys...)
		switch {
		case strings.HasPrefix(line, "package: "):
			b.pkg = strings.TrimPrefix(line, "package: ")
		case strings.HasPrefix(line, "warning: "), strings.HasPrefix(line, "note: "):
			b.warnings = append(b.warnings, line)
		}
	}
}

func (b *bringing) warn(format string, args ...any) {
	b.warnings = append(b.warnings, scrub.Text(fmt.Sprintf(format, args...), b.keys...))
}

// toolRefused is a download that was refused: the pod goes on without the package.
type toolRefused struct{ reason string }

func (e toolRefused) Error() string { return e.reason }

// putTool downloads fomo-agents from this tool's own suite release, checks it against that release's manifest and puts
// it on the pod for the platform the pod reports.
func (b *bringing) putTool(ctx context.Context) error {
	arch, err := b.root(ctx, "uname -m", nil)
	if err != nil {
		return b.fail("the pod's machine type could not be read (%v)", err)
	}
	platform := map[string]string{"x86_64": "linux-amd64", "aarch64": "linux-arm64"}[strings.TrimSpace(arch)]
	base := b.d.ReleasesURL
	if base == "" {
		base = DefaultReleases
	}
	data, err := downloadTool(ctx, http.DefaultClient, base, b.d.Suite, platform)
	if err != nil {
		return toolRefused{err.Error()}
	}
	if err := b.d.Dial(AsPool, b.access()).Upload(ctx, agentsBinary, data); err != nil {
		return b.fail("%s could not be put on the pod (%v)", agentsTool, err)
	}
	_, err = b.root(ctx, "chmod 755 "+podssh.Quote(agentsBinary), nil)
	return b.wrap(err, agentsTool+" could not be made runnable")
}

// downloadTool is the binary of fomo-agents for the platform in the suite's release: the release's manifest is read first
// and the binary is refused unless its sha256 is the manifest's. A local build has no release to download from.
func downloadTool(ctx context.Context, c *http.Client, base, suite, platform string) ([]byte, error) {
	if suite == "" || suite == "(devel)" {
		return nil, errors.New("this dev-pod is a local build (devel), so it has no release to download " + agentsTool + " from")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	get := func(url string) ([]byte, error) {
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
	dir := strings.TrimSuffix(base, "/") + "/download/" + suite + "/"
	raw, err := get(dir + "manifest.json")
	if err != nil {
		return nil, err
	}
	m, err := manifest.Read(strings.NewReader(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("%smanifest.json is not a suite manifest (%v)", dir, err)
	}
	tool, ok := m.Tools[agentsTool]
	if !ok {
		return nil, fmt.Errorf("suite %s has no %s", suite, agentsTool)
	}
	file, ok := tool.Files[platform]
	if !ok {
		return nil, fmt.Errorf("suite %s has no %s binary for the pod's platform %q", suite, agentsTool, platform)
	}
	data, err := get(dir + file.Name)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != file.SHA256 {
		return nil, fmt.Errorf("refused %s%s: its sha256 is %s, the manifest says %s", dir, file.Name, got, file.SHA256)
	}
	return data, nil
}
