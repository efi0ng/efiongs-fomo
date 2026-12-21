package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf16"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Remote is a target reached with one key, pinned to the host key the machine file holds: a login that meets another is refused
// before anything is sent. It is a devpod.Pod, and knows what each operating system needs for the few things done on a target.
// Windows' ssh shell may be cmd.exe or PowerShell, so every Windows command is one PowerShell 7 program started with its script as
// an encoded argument, which both shells run the same way.
type Remote struct {
	Client *podssh.Client
	Target config.Target
}

func (r Remote) where() podssh.Target {
	return podssh.Target{Address: r.Target.Address, Port: r.Target.Port, User: r.Target.User}
}

// Exec runs a command line in the target's ssh shell.
func (r Remote) Exec(ctx context.Context, command string, stdin []byte, out io.Writer) (int, error) {
	return r.Client.Exec(ctx, r.where(), r.Target.HostKey, command, stdin, out)
}

// Upload writes data to a file on the target that only the target's user can read, making its folder. The data is the command's
// input, never its text.
func (r Remote) Upload(ctx context.Context, file string, data []byte) error {
	if !r.Target.Windows() {
		return r.Client.Upload(ctx, r.where(), r.Target.HostKey, file, data)
	}
	return r.check(r.Exec(ctx, WindowsCommand(uploadScript(file)), data, nil))
}

func (r Remote) check(rc int, err error) error {
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit status %d", rc)
	}
	return err
}

// Join is a path under the target's folder in the target's own form.
func (r Remote) Join(parts ...string) string {
	if r.Target.Windows() {
		return strings.Join(append([]string{strings.TrimRight(r.Target.Folder, `\/`)}, parts...), `\`)
	}
	return path.Join(append([]string{r.Target.Folder}, parts...)...)
}

// maxWindowsLine is what one command line of a Windows ssh shell takes: cmd.exe's 8,191 characters, less its own words.
const maxWindowsLine = 8191 - 40

// Run runs a script of the target's own system and returns what it printed. A nonzero exit is an error carrying the end of it.
func (r Remote) Run(ctx context.Context, script string, stdin []byte) (string, error) {
	var out bytes.Buffer
	rc, err := r.Stream(ctx, script, stdin, &out)
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit %d: %s", rc, tail(out.String()))
	}
	return out.String(), err
}

// Stream runs a script of the target's own system, its output going to out as it comes, and returns its exit status. A Windows
// script whose encoded command line would not fit in cmd.exe's is put on the target as a file first and run from it.
func (r Remote) Stream(ctx context.Context, script string, stdin []byte, out io.Writer) (int, error) {
	if !r.Target.Windows() {
		return r.Exec(ctx, script, stdin, out)
	}
	line := WindowsCommand(script)
	if len(line) <= maxWindowsLine {
		return r.Exec(ctx, line, stdin, out)
	}
	sum := sha256.Sum256([]byte(script))
	file := r.Join("tmp", "script-"+hex.EncodeToString(sum[:6])+".ps1")
	if err := r.Upload(ctx, file, []byte("$ErrorActionPreference = 'Stop'\n"+script)); err != nil {
		return 0, fmt.Errorf("a script could not be put on the target (%v)", err)
	}
	rc, err := r.Exec(ctx, `pwsh -NoProfile -NonInteractive -File "`+file+`"`, stdin, out)
	_, _ = r.RunLine(ctx, WindowsCommand("Remove-Item -LiteralPath "+psQuote(file)+" -Force -ErrorAction SilentlyContinue"), nil)
	return rc, err
}

// RunLine is Run of a command line that is ready for the target's ssh shell, such as a receiver's.
func (r Remote) RunLine(ctx context.Context, command string, stdin []byte) (string, error) {
	var out bytes.Buffer
	rc, err := r.Exec(ctx, command, stdin, &out)
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit %d: %s", rc, tail(out.String()))
	}
	return out.String(), err
}

// Exists is whether a folder is on the target.
func (r Remote) Exists(ctx context.Context, dir string) (bool, error) {
	script, no := "[ -d "+podssh.Quote(dir)+" ]", 1
	if r.Target.Windows() {
		script, no = "if (Test-Path -LiteralPath "+psQuote(dir)+" -PathType Container) { exit 0 } else { exit 3 }", 3
	}
	var out bytes.Buffer
	command := script
	if r.Target.Windows() {
		command = WindowsCommand(script)
	}
	rc, err := r.Exec(ctx, command, nil, &out)
	switch {
	case err != nil:
		return false, err
	case rc == 0:
		return true, nil
	case rc == no:
		return false, nil
	}
	return false, fmt.Errorf("exit %d: %s", rc, tail(out.String()))
}

// MakeRunnable lets the target's user run a file it holds. Windows runs what it is told to.
func (r Remote) MakeRunnable(ctx context.Context, file string) error {
	if r.Target.Windows() {
		return nil
	}
	_, err := r.Run(ctx, "chmod 755 "+podssh.Quote(file), nil)
	return err
}

// Platform is the release asset platform of the target: Windows is amd64 (the release builds no other), Linux is asked.
func (r Remote) Platform(ctx context.Context) (string, error) {
	if r.Target.Windows() {
		return "windows-amd64", nil
	}
	arch, err := r.Run(ctx, "uname -m", nil)
	if err != nil {
		return "", err
	}
	platform := map[string]string{"x86_64": "linux-amd64", "aarch64": "linux-arm64"}[strings.TrimSpace(arch)]
	if platform == "" {
		return "", fmt.Errorf("the target's machine type %q has no build", strings.TrimSpace(arch))
	}
	return platform, nil
}

// ReceiverLine is the command line that runs the receiver (a program file on the target) in the target's ssh shell, with its
// standard input passed on: what the feed record names and the Monitor's renewals run.
func (r Remote) ReceiverLine(program string, args ...string) string {
	if r.Target.Windows() {
		return `pwsh -NoProfile -NonInteractive -Command "& ` + strings.Join(append([]string{psQuote(program)}, args...), " ") + `"`
	}
	return strings.Join(append([]string{podssh.Quote(program)}, args...), " ")
}

// HostKeyChanged is whether err is the target showing a key other than the machine file's.
func HostKeyChanged(err error) bool { return errors.Is(err, podssh.ErrHostKeyChanged) }

// WindowsCommand is a PowerShell 7 script as one command line for any Windows ssh shell. -OutputFormat Text keeps an error on
// stderr plain: with -EncodedCommand and a redirected stderr, PowerShell writes it as CLIXML markup.
func WindowsCommand(script string) string {
	words := utf16.Encode([]rune("$ErrorActionPreference = 'Stop'\n" + script))
	raw := make([]byte, 0, 2*len(words))
	for _, w := range words {
		raw = append(raw, byte(w), byte(w>>8))
	}
	return "pwsh -NoProfile -NonInteractive -OutputFormat Text -EncodedCommand " + base64.StdEncoding.EncodeToString(raw)
}

// uploadScript makes the file private to the user before a byte is written: its folder, an empty file, its access list cut to
// this user alone, then the standard input.
func uploadScript(file string) string {
	p := psQuote(file)
	return `$path = ` + p + `
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $path) | Out-Null
$me = [Security.Principal.WindowsIdentity]::GetCurrent().User
# A file this script made earlier is kept as it is: Set-Acl on it asks for SeSecurityPrivilege, which a standard user's ssh logon lacks. Any other file is replaced.
if (Test-Path -LiteralPath $path) {
    $held = Get-Acl -LiteralPath $path
    $rules = @($held.Access)
    if (-not ($held.AreAccessRulesProtected -and $rules.Count -eq 1 -and $rules[0].IdentityReference.Translate([Security.Principal.SecurityIdentifier]) -eq $me)) { Remove-Item -LiteralPath $path -Force }
}
if (-not (Test-Path -LiteralPath $path)) {
    New-Item -ItemType File -Path $path | Out-Null
    $acl = Get-Acl -LiteralPath $path
    $acl.SetAccessRuleProtection($true, $false)
    foreach ($rule in @($acl.Access)) { [void]$acl.RemoveAccessRule($rule) }
    $acl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule($me, 'FullControl', 'Allow')))
    Set-Acl -LiteralPath $path -AclObject $acl
}
$source = [Console]::OpenStandardInput()
$stream = [IO.File]::Open($path, 'Truncate', 'Write')
try { $source.CopyTo($stream) } finally { $stream.Dispose() }`
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = "..." + s[len(s)-300:]
	}
	return s
}
