package target

import (
	"context"
	"fmt"
	"strings"
)

// sessionPrograms are the harnesses whose running session an install must not replace.
var sessionPrograms = []string{"claude", "opencode"}

// RunningSessions are the Claude Code and OpenCode programs the target's own user is running, a line each ("claude (process
// 1234)"): an install under such a session would swap files it holds open. Another user's processes are not looked at.
//
// Linux reads /proc: a process of this user whose name, or first two words of its command line, is the program (an npm shim runs
// as `node .../claude`). Windows lists the processes with Get-Process and keeps those whose Path it can read: an ssh logon is a
// standard user's, who may open only its own processes that far (tasklist and WMI are refused to it, and Get-Process has no owner
// without administrator rights). An elevated logon reads every user's Path, so it keeps those whose owner (Get-Process
// -IncludeUserName) is itself. A listing that fails is an error, never "nothing running".
func RunningSessions(ctx context.Context, r Remote) ([]string, error) {
	return runningNamed(ctx, r, sessionPrograms)
}

func runningNamed(ctx context.Context, r Remote, names []string) ([]string, error) {
	l := layout{r: r}
	script := `[ -d /proc/self ] || { echo "/proc cannot be read"; exit 1; }
me=$(id -u)
for d in /proc/[0-9]*; do
  [ "$(stat -c %u "$d" 2>/dev/null)" = "$me" ] || continue
  { cat "$d/comm"; tr '\0' '\n' < "$d/cmdline" | head -n 2; } 2>/dev/null | while IFS= read -r w; do
    case ${w##*/} in ` + strings.Join(names, "|") + `) echo "${w##*/} ${d#/proc/}"; break ;; esac
  done
done
true`
	if l.win() {
		script = windowsListing(l, names)
	}
	out, err := r.Run(ctx, script, nil)
	if err != nil {
		return nil, fmt.Errorf("the programs the account runs could not be listed (%v)", err)
	}
	var found []string
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if f := strings.Fields(strings.ReplaceAll(line, "\t", " ")); len(f) == 2 {
			found = append(found, fmt.Sprintf("%s (process %s)", f[0], f[1]))
		}
	}
	return found, nil
}

// windowsListing is the PowerShell that prints "name<TAB>id" for each own process of the named programs, and exits 1 saying why when
// the processes cannot be listed.
func windowsListing(l layout, names []string) string {
	return `$ErrorActionPreference = 'Stop'
$me = [Security.Principal.WindowsIdentity]::GetCurrent().Name
$elevated = ([Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
try { $all = if ($elevated) { Get-Process -IncludeUserName } else { Get-Process } } catch { Write-Output "the processes could not be listed: $($_.Exception.Message)"; exit 1 }
$names = @(` + l.quoteAll(names) + `)
foreach ($p in $all) {
    $own = if ($elevated) { $p.UserName -eq $me } else { [bool]$p.Path }
    if ($names -contains $p.Name -and $own) { "$($p.Name)` + "`t" + `$($p.Id)" }
}
exit 0`
}
