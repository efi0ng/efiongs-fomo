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

// agents places the workflow package into each repository whose factory.toml (at its root) has an [agents] table: it runs
// after the set-up and the update, so the clones exist and --latest has updated the harness. Each placing is
// `fomo-agents install --project --user-settings` in that clone as the work user (the orchestrator model goes into the work
// user's own settings, the project's tracked settings are never written), and there is no home-folder install as well. A
// repository without the table is left exactly as it was. Anything that keeps the package off the pod but not the work
// going is a warning in the result; a failing install fails the stage.
func (b *bringing) agents(ctx context.Context) error {
	var placing []agentsRepo
	for _, repo := range b.c.Repos {
		file := path.Join(repo, "factory.toml")
		text, err := b.command(ctx, "reading "+file, "[ ! -f "+podssh.Quote(file)+" ] || cat "+podssh.Quote(file), 60)
		if err != nil {
			return err
		}
		section, has, perr := agentsTable(text)
		switch {
		case perr != nil:
			b.warn("warning: %s is not valid TOML (%v): the workflow package was not placed in %s", file, perr, repo)
		case has:
			section.repo, section.file = repo, file
			placing = append(placing, section)
		}
	}
	if len(placing) == 0 {
		return nil
	}
	for _, s := range placing {
		if len(s.harnesses) > 0 && !slices.Contains(s.harnesses, b.q.Harness) {
			b.warn("warning: %s is not one of the harnesses in agents.harnesses of %s (%s): it gets the package's defaults", b.q.Harness, s.file, strings.Join(s.harnesses, ", "))
		}
	}
	if err := b.putTool(ctx); err != nil {
		var refused toolRefused
		if errors.As(err, &refused) {
			b.warn("warning: the workflow package was not placed: %v", err)
			return nil
		}
		return err
	}
	if _, err := b.root(ctx, syncPluginInstall, nil); err != nil {
		return b.fail("%s could not be set for the work user (%v)", syncPluginVar, err)
	}
	for _, s := range placing {
		out, err := b.command(ctx, "the workflow package install in "+s.repo, agentsBinary+" install --project --user-settings --config "+podssh.Quote(s.file)+" "+podssh.Quote(s.repo), agentsSeconds)
		b.read(out)
		if err != nil {
			return err
		}
		b.chooseModel(s)
	}
	return nil
}

// syncPluginVar makes a fresh Claude Code home load the project's plugin at its first start. /etc/environment is what PAM
// gives a login by ssh (as for PI_SKIP_VERSION_CHECK in the image), so a pod needs no image change.
const (
	syncPluginVar     = "CLAUDE_CODE_SYNC_PLUGIN_INSTALL"
	syncPluginInstall = "grep -qx '" + syncPluginVar + "=1' /etc/environment || echo '" + syncPluginVar + "=1' >> /etc/environment"
)

// chooseModel notes the orchestrator model an install wrote into the work user's settings (--user-settings), and warns
// when a later repository names another one: its install overwrote the earlier. A harness the repository does not list
// gets none.
func (b *bringing) chooseModel(s agentsRepo) {
	model := s.models[b.q.Harness]
	if model == "" || (len(s.harnesses) > 0 && !slices.Contains(s.harnesses, b.q.Harness)) {
		return
	}
	if b.model != "" && b.model != model {
		b.warn("warning: %s names the model %s for %s, replacing %s from an earlier repository in the work user's settings", s.file, model, b.q.Harness, b.model)
	}
	b.model = model
}

// agentsRepo is what one repository's factory.toml says in [agents].
type agentsRepo struct {
	repo, file string
	harnesses  []string
	models     map[string]string // harness -> [agents.<harness>] model
}

// agentsTable is whether the file has an [agents] table, parsed as TOML so that a comment or a string holding the words
// does not count, with the harnesses and the orchestrator models the table names.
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
	section.models = map[string]string{}
	for h, v := range f.Agents {
		if t, ok := v.(map[string]any); ok {
			if m, ok := t["model"].(string); ok {
				section.models[h] = m
			}
		}
	}
	return section, true, nil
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
