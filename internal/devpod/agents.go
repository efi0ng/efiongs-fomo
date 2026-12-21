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

	"github.com/efi0ng/efiongs-fomo/internal/accounthooks"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

const (
	// DefaultReleases is where the suite's releases are downloaded from.
	DefaultReleases = "https://github.com/efi0ng/efiongs-fomo/releases"
	agentsTool      = "fomo-agents"
	agentsBinary    = toolDir + agentsTool
	toolDir         = "/usr/local/bin/"
	usageTool       = "model-use"
	agentsSeconds   = 300
	maxDownload     = 256 << 20
)

// agents places the workflow package into each repository whose factory.toml (at its root) has an [agents] table: it runs
// after the set-up and the update, so the clones exist and --latest has updated the harness. Each placing is
// `fomo-agents install --project` in that clone as the work user (nothing is written in the work user's own settings or
// the project's tracked ones; a session gets .fomo and the orchestrator model through `fomo-agents run`). A repository
// without the table is left exactly as it was. Anything that keeps the package off the pod but not the work
// going is a warning in the result; a failing install fails the stage, and so does a package that cannot be placed when a
// setup hook has to run.
func (b *bringing) agents(ctx context.Context) error {
	var placing []agentsRepo
	for _, repo := range b.c.Repos {
		file := path.Join(repo, "factory.toml")
		text, err := b.command(ctx, "reading "+file, "[ ! -f "+podssh.Quote(file)+" ] || cat "+podssh.Quote(file), 60)
		if err != nil {
			return err
		}
		section, has, perr := agentsTable(text)
		if !b.hooked() && perr == nil {
			b.noteUnrunHook(text, repo)
		}
		switch {
		case perr != nil:
			b.warn("warning: %s is not valid TOML (%v): the workflow package was not placed in %s", file, perr, repo)
		case has:
			section.repo, section.file = repo, file
			placing = append(placing, section)
		}
	}
	if len(placing) == 0 && !b.hooked() { // the hook route needs the tool for the settings and the hooks
		return nil
	}
	for _, s := range placing {
		if len(s.harnesses) > 0 && !slices.Contains(s.harnesses, b.q.Harness) {
			b.warn("warning: %s is not one of the harnesses in agents.harnesses of %s (%s): it gets the package's defaults", b.q.Harness, s.file, strings.Join(s.harnesses, ", "))
		}
	}
	if err := b.putTool(ctx, agentsTool); err != nil {
		var refused toolRefused
		if errors.As(err, &refused) {
			if b.hooked() { // the hooks could not run without it
				return b.fail("the workflow package could not be placed, so the setup hook cannot run: %v", err)
			}
			b.warn("warning: the workflow package was not placed: %v", err)
			return nil
		}
		return err
	}
	for _, s := range placing {
		out, err := b.command(ctx, "the workflow package install in "+s.repo, agentsBinary+" install --project --config "+podssh.Quote(s.file)+" "+podssh.Quote(s.repo), b.limit(agentsSeconds))
		b.read(out)
		if err != nil {
			return err
		}
	}
	return nil
}

// agentsRepo is what one repository's factory.toml says in [agents].
type agentsRepo struct {
	repo, file string
	harnesses  []string
}

// agentsTable is whether the file has an [agents] table, parsed as TOML so that a comment or a string holding the words
// does not count, with the harnesses the table names.
func agentsTable(text string) (section agentsRepo, has bool, err error) {
	var f struct {
		Agents map[string]any `toml:"agents"`
	}
	if _, err := toml.Decode(text, &f); err != nil {
		return agentsRepo{}, false, err
	}
	if f.Agents == nil {
		return agentsRepo{}, false, nil
	}
	list, _ := f.Agents["harnesses"].([]any)
	for _, h := range list {
		if s, ok := h.(string); ok {
			section.harnesses = append(section.harnesses, s)
		}
	}
	return section, true, nil
}

// noteUnrunHook says once that a clone declares a Linux setup hook that this pod's [commands] setup does not run.
func (b *bringing) noteUnrunHook(text, repo string) {
	if h, err := accounthooks.Parse(text); err == nil && h.Setup.Linux != "" {
		b.warn("note: %s declares a setup hook for linux, which is not run here because the project's file has [commands] setup", path.Join(repo, "factory.toml"))
	}
}

// HasAgentsTable is whether a factory.toml's text has an [agents] table, as an `up` places the workflow package only then.
func HasAgentsTable(text string) (bool, error) {
	_, has, err := agentsTable(text)
	return has, err
}

// read keeps the install's tag and its warnings and notes, as the tool prints them.
func (b *bringing) read(out string) {
	for _, line := range strings.Split(out, "\n") {
		line = scrub.Text(strings.TrimSpace(line), b.keys...)
		switch {
		case strings.HasPrefix(line, "package: "):
			if tag := strings.TrimPrefix(line, "package: "); !slices.Contains(strings.Split(b.pkg, ", "), tag) {
				b.pkg = strings.TrimPrefix(b.pkg+", "+tag, ", ")
			}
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

// usage places model-use, which the guard's usage command runs, on every pod. Like fomo-agents it comes from this tool's own
// suite release. It never fails `up`: whatever keeps it off the pod (a refused download, a failed upload or chmod) is a
// warning, and the pod goes on without it.
func (b *bringing) usage(ctx context.Context) error {
	if err := b.putTool(ctx, usageTool); err != nil {
		b.warn("warning: %s was not placed, so the pod's usage is not read: %v", usageTool, err)
	}
	return nil
}

// putTool downloads the named tool from this tool's own suite release, checks it against that release's manifest and puts
// it in /usr/local/bin on the pod for the platform the pod reports.
func (b *bringing) putTool(ctx context.Context, tool string) error {
	arch, err := b.root(ctx, "uname -m", nil)
	if err != nil {
		return b.fail("the pod's machine type could not be read (%v)", err)
	}
	platform := map[string]string{"x86_64": "linux-amd64", "aarch64": "linux-arm64"}[strings.TrimSpace(arch)]
	if b.d.ToolsDir != "" {
		data, sha, found, err := LocalTool(b.d.ToolsDir, tool)
		if err != nil {
			return toolRefused{err.Error()}
		}
		if found {
			if platform != "linux-amd64" {
				return toolRefused{fmt.Sprintf("%s in --pod-tools is a linux-amd64 build and the pod is %q", tool, strings.TrimSpace(arch))}
			}
			b.warn("%s", NoteLocalTool(tool, b.d.ToolsDir, sha))
			return b.upload(ctx, tool, data)
		}
	}
	base := b.d.ReleasesURL
	if base == "" {
		base = DefaultReleases
	}
	data, err := DownloadTool(ctx, http.DefaultClient, base, b.d.Suite, platform, tool)
	if err != nil {
		return toolRefused{err.Error()}
	}
	return b.upload(ctx, tool, data)
}

// upload puts the tool's bytes in /usr/local/bin and makes it runnable: the same file, mode and owner (root) whatever its source.
func (b *bringing) upload(ctx context.Context, tool string, data []byte) error {
	if err := b.d.Dial(AsPool, b.access()).Upload(ctx, toolDir+tool, data); err != nil {
		return b.fail("%s could not be put on the pod (%v)", tool, err)
	}
	_, err := b.root(ctx, "chmod 755 "+podssh.Quote(toolDir+tool), nil)
	return b.wrap(err, tool+" could not be made runnable")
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
