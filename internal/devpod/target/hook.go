package target

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// HookLimit is how long a setup hook may run before it is stopped with all it started.
const HookLimit = 2 * time.Hour

// timedOut is the exit status of a hook that was stopped at its limit (GNU timeout's, and the Windows script's own).
const timedOut = 124

// The product's own clone in the target's two forms.
func (l layout) join(dir, name string) string {
	if l.win() {
		return strings.TrimRight(dir, `\/`) + `\` + name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

// pathLines puts the account's own tools first on the path, as the launcher does, so a command finds fomo-agents.
func (l layout) pathLines() string {
	pinned := PinnedFolders(l.r, l.tools)
	if l.win() {
		return "$PSNativeCommandArgumentPassing = 'Standard'\n" + session.WindowsPathLines(session.WindowsSettings{PathFirst: l.r.Target.PathFirst, ToolsFirst: pinned})
	}
	return session.PathLines(session.LauncherSettings{PathFirst: l.r.Target.PathFirst, ToolsFirst: pinned})
}

// tempFolder is the folder the account's sessions have as their temp folder on Windows ("" on Linux: the system's).
func (l layout) tempFolder() string {
	if l.win() {
		return l.r.Join("tmp")
	}
	return ""
}

func (q SetupRequest) layout() (layout, error) {
	tools, err := q.Install.tools()
	if err != nil {
		return layout{}, err
	}
	return layout{q.Remote, tools}, nil
}

// HookRequest is one product's setup hook to run in its clone.
type HookRequest struct {
	Remote Remote
	Pins   []pins.Tool
	// Dir is the clone, Limit how long the hook may run (HookLimit when 0).
	Dir   string
	Limit time.Duration
	// Out shows the hook's output as it comes.
	Out io.Writer
}

// RunHook runs the product's setup hook as a process of its own in its clone: FOMO_PLACE is target, it has no input, the
// account's temp folder (Windows) and the launcher's path, and it is stopped with everything it started at the limit. A hook
// the product does not declare for this system is no failure. The error of a failed hook holds the end of its output.
func RunHook(ctx context.Context, q HookRequest) error {
	tools := q.Pins
	if tools == nil {
		var err error
		if tools, err = pins.All(); err != nil {
			return err
		}
	}
	l := layout{q.Remote, tools}
	limit := q.Limit
	if limit == 0 {
		limit = HookLimit
	}
	tail := &tailWriter{out: q.Out}
	rc, err := q.Remote.Stream(ctx, l.hookScript(q.Dir, limit), nil, tail)
	switch {
	case err != nil:
		return fmt.Errorf("the setup hook could not be run (%v)", err)
	case rc == timedOut:
		return fmt.Errorf("the setup hook ran past its limit of %s and was stopped with all it started; the end of its output: %s", limit, tail.String())
	case rc != 0:
		return fmt.Errorf("the setup hook failed (exit %d); the end of its output: %s", rc, tail.String())
	}
	return nil
}

func (l layout) hookScript(dir string, limit time.Duration) string {
	config := l.join(dir, "factory.toml")
	if !l.win() {
		return l.pathLines() + `
cd ` + podssh.Quote(dir) + ` || exit 1
cmd=$(fomo-agents hook setup --config ` + podssh.Quote(config) + `) || { echo 'the setup hook could not be read' >&2; exit 1; }
[ -n "$cmd" ] || exit 0
FOMO_PLACE=target; export FOMO_PLACE
exec timeout -k 10 ` + strconv.FormatFloat(limit.Seconds(), 'f', -1, 64) + ` sh -c "$cmd" </dev/null`
	}
	tmp := l.tempFolder()
	return l.pathLines() + `
New-Item -ItemType Directory -Force -Path ` + psQuote(tmp) + ` | Out-Null
$env:TEMP = $env:TMP = ` + psQuote(tmp) + `
$env:FOMO_PLACE = 'target'
Set-Location -LiteralPath ` + psQuote(dir) + `
$command = & fomo-agents hook setup --config ` + psQuote(config) + `
if ($LASTEXITCODE -ne 0) { [Console]::Error.WriteLine('the setup hook could not be read'); exit 1 }
$command = ($command -join "` + "`n" + `").Trim()
if (-not $command) { exit 0 }
$info = [Diagnostics.ProcessStartInfo]::new((Get-Process -Id $PID).Path)
$info.UseShellExecute = $false
$info.RedirectStandardInput = $true
$info.WorkingDirectory = ` + psQuote(dir) + `
foreach ($word in '-NoProfile', '-NonInteractive', '-Command', $command) { $info.ArgumentList.Add($word) }
$hook = [Diagnostics.Process]::Start($info)
$hook.StandardInput.Close()
if (-not $hook.WaitForExit(` + strconv.FormatInt(limit.Milliseconds(), 10) + `)) {
    & taskkill /T /F /PID $hook.Id | Out-Null
    $hook.WaitForExit()
    exit ` + strconv.Itoa(timedOut) + `
}
exit $hook.ExitCode`
}

// tailWriter passes what it is given on and keeps the last of it.
type tailWriter struct {
	out io.Writer
	buf bytes.Buffer
}

const tailKeep = 600

func (t *tailWriter) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - tailKeep; over > 0 {
		t.buf.Next(over)
	}
	if t.out != nil {
		return t.out.Write(p)
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	return strings.TrimSpace(strings.ReplaceAll(t.buf.String(), "\r", ""))
}
