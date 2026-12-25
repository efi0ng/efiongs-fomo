package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/toolrelease"
)

// The Factory's own programs (the reporter model-use too, and cistore, which `progress` sends a note through) placed in tools/bin
// beside the pinned ones, and the needs-you client's file in the target's folder.
var factoryTools = []string{"fomo-agents", "needs-you", "model-use", "cistore"}

// ToolFiles are the files of a --pod-tools folder that `target setup` can place (either platform's): pod-login and the Factory's programs.
func ToolFiles() []string {
	var files []string
	for _, name := range append([]string{loginTool}, factoryTools...) {
		files = append(files, name, name+".exe")
	}
	return files
}

const needsYouFile = "needs-you.toml"

// InstallRequest is what the installs on one target need.
type InstallRequest struct {
	Remote Remote
	// Pins are the tools to install; the Factory's pin file when nil.
	Pins []pins.Tool
	// Suite and ReleasesURL say where the Factory's programs come from (their sha256 checked against the release's manifest);
	// ToolsDir is a --pod-tools folder whose build of any of them is placed instead.
	Suite, ReleasesURL, ToolsDir string
	// HTTP downloads the pinned archives and the release; http.DefaultClient when nil.
	HTTP *http.Client
}

func (q InstallRequest) client() *http.Client {
	if q.HTTP != nil {
		return q.HTTP
	}
	return http.DefaultClient
}

func (q InstallRequest) tools() ([]pins.Tool, error) {
	if q.Pins != nil {
		return q.Pins, nil
	}
	return pins.All()
}

// Item is one thing the set-up has to put on the target: what it is, what the target has now ("" for nothing) and what it is to
// have. The source is one of: a pinned tool, a program of the suite's release, a --pod-tools build, or the needs-you file's text.
type Item struct {
	Name, Have, Want string
	pin              *pins.Tool
	release          *toolrelease.ReleaseFile
	local            []byte
	text             string
}

// Due is what an install would change on a target, found without changing anything.
type Due struct {
	Platform string
	Items    []Item
}

// Empty is whether the target is up to date.
func (d Due) Empty() bool { return len(d.Items) == 0 }

// Lines says what is due, a line each, for the caller to print before anything is changed.
func (d Due) Lines() []string {
	out := make([]string, len(d.Items))
	for i, it := range d.Items {
		have := "not installed"
		if it.Have != "" {
			have = "now " + it.Have
		}
		out[i] = fmt.Sprintf("due: %s %s (%s)", it.Name, it.Want, have)
	}
	return out
}

// InstallPlatform is the platform the pins have a build for: Windows is amd64, a Linux target must be x86_64. Anything else is
// refused here, before a download.
func InstallPlatform(ctx context.Context, r Remote) (string, error) {
	if r.Target.Windows() {
		return pins.WindowsAMD64, nil
	}
	arch, err := r.Run(ctx, "uname -m", nil)
	if err != nil {
		return "", fmt.Errorf("the target's machine type could not be read (%v)", err)
	}
	if m := strings.TrimSpace(arch); m != "x86_64" {
		return "", fmt.Errorf("the target %s is %q: the pinned tools are built for x86_64 only", r.Target.Name, m)
	}
	return pins.LinuxAMD64, nil
}

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)

// PlanInstalls finds what is due on the target by running what is installed there (the pinned tools' versions, and the sha256 of
// the Factory's programs and of the needs-you file), without changing anything or downloading a tool. needsYouSource is the
// label the target's needs-you client sends under.
func PlanInstalls(ctx context.Context, q InstallRequest, needsYouSource string) (Due, error) {
	tools, err := q.tools()
	if err != nil {
		return Due{}, err
	}
	platform, err := InstallPlatform(ctx, q.Remote)
	if err != nil {
		return Due{}, err
	}
	l := layout{q.Remote, tools}
	state, err := probe(ctx, l, tools)
	if err != nil {
		return Due{}, err
	}
	due := Due{Platform: platform}
	for i := range tools {
		t := &tools[i]
		if have := versionRe.FindString(state["version "+t.Name]); have != t.Version {
			due.Items = append(due.Items, Item{Name: t.Name, Have: have, Want: t.Version, pin: t})
		}
	}
	for _, name := range factoryTools {
		item, err := q.factoryItem(ctx, l, platform, name, state["sha "+name])
		if err != nil {
			return Due{}, err
		}
		if item != nil {
			due.Items = append(due.Items, *item)
		}
	}
	text := NeedsYouFile(q.Remote, needsYouSource)
	if sum := sha256.Sum256([]byte(text)); state["sha "+needsYouFile] != hex.EncodeToString(sum[:]) {
		due.Items = append(due.Items, Item{Name: needsYouFile, Want: "the account's own", text: text})
	}
	return due, nil
}

// factoryItem is the Factory's program that the target lacks or holds another build of: the --pod-tools build when the folder
// has one, else the suite release's.
func (q InstallRequest) factoryItem(ctx context.Context, l layout, platform, name, held string) (*Item, error) {
	file := l.exe(name)
	if q.ToolsDir != "" {
		data, sum, found, err := toolrelease.LocalTool(q.ToolsDir, file)
		if err != nil {
			return nil, err
		}
		if found {
			if held == sum {
				return nil, nil
			}
			return &Item{Name: name, Have: short(held), Want: fmt.Sprintf("the build in %s (sha256 %s)", q.ToolsDir, sum), local: data}, nil
		}
	}
	base := q.ReleasesURL
	if base == "" {
		base = toolrelease.DefaultReleases
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	f, err := toolrelease.ToolFile(ctx, q.client(), base, q.Suite, platform, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if held == f.SHA256 {
		return nil, nil
	}
	return &Item{Name: name, Have: short(held), Want: "release " + q.Suite, release: &f}, nil
}

func short(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}

// NeedsYouSource is the label the target's needs-you client sends its list under: pc.<target's name>.
func NeedsYouSource(t config.Target) string { return "pc." + t.Name }

// NeedsYouFile is the text of the needs-you client's file on a target: a source label and a state folder, and no broker.
func NeedsYouFile(r Remote, source string) string {
	return fmt.Sprintf("source = %q\nstate_dir = %s\n", source, tomlString(r.Join("needs-you")))
}

// tomlString is s as a TOML string: a literal one (a Windows path keeps its backslashes) unless s holds an apostrophe or a line
// break, then a basic one, whose JSON escapes TOML reads the same.
func tomlString(s string) string {
	if !strings.ContainsAny(s, "'\r\n") {
		return "'" + s + "'"
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSpace(b.String())
}

// probe asks the target what it holds: each pinned program's `--version` and the sha256 of the Factory's programs and file.
func probe(ctx context.Context, l layout, tools []pins.Tool) (map[string]string, error) {
	var b strings.Builder
	folders := PinnedFolders(l.r, tools)
	if l.win() {
		b.WriteString(l.pathWith(folders...) + "\n")
		b.WriteString("function Read-Version($p) { if (Test-Path -LiteralPath $p) { try { & $p --version 2>$null | Select-Object -First 1 } catch { '' } } }\n")
		b.WriteString("function Read-Sum($p) { if (Test-Path -LiteralPath $p) { (Get-FileHash -Algorithm SHA256 -LiteralPath $p).Hash.ToLower() } }\n")
		for _, t := range tools {
			fmt.Fprintf(&b, "\"version`t%s`t$(Read-Version %s)\"\n", t.Name, psQuote(l.program(t)))
		}
		for _, name := range factoryTools {
			fmt.Fprintf(&b, "\"sha`t%s`t$(Read-Sum %s)\"\n", name, psQuote(l.bin(l.exe(name))))
		}
		fmt.Fprintf(&b, "\"sha`t%s`t$(Read-Sum %s)\"\n", needsYouFile, psQuote(l.r.Join(needsYouFile)))
	} else {
		b.WriteString(l.pathWith(folders...) + "\n")
		b.WriteString("v() { [ -x \"$1\" ] && \"$1\" --version 2>/dev/null | head -n 1; true; }\n")
		b.WriteString("h() { [ -f \"$1\" ] && sha256sum \"$1\" | cut -d' ' -f1; true; }\n")
		for _, t := range tools {
			fmt.Fprintf(&b, "printf 'version\\t%s\\t%%s\\n' \"$(v %s)\"\n", t.Name, podssh.Quote(l.program(t)))
		}
		for _, name := range factoryTools {
			fmt.Fprintf(&b, "printf 'sha\\t%s\\t%%s\\n' \"$(h %s)\"\n", name, podssh.Quote(l.bin(name)))
		}
		fmt.Fprintf(&b, "printf 'sha\\t%s\\t%%s\\n' \"$(h %s)\"\n", needsYouFile, podssh.Quote(l.r.Join(needsYouFile)))
	}
	out, err := l.r.Run(ctx, b.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("what the target holds could not be read (%v)", err)
	}
	state := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if f := strings.Split(line, "\t"); len(f) == 3 {
			state[f[0]+" "+f[1]] = strings.TrimSpace(f[2])
		}
	}
	if len(state) == 0 {
		return nil, errors.New("what the target holds could not be read: the probe printed nothing")
	}
	return state, nil
}
