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
// as `node .../claude`). Windows asks tasklist for this user's processes by image name: Get-Process has no owner without
// administrator rights, and WMI is refused to an ssh logon.
func RunningSessions(ctx context.Context, r Remote) ([]string, error) {
	return runningNamed(ctx, r, sessionPrograms)
}

func runningNamed(ctx context.Context, r Remote, names []string) ([]string, error) {
	l := layout{r: r}
	script := `me=$(id -u)
for d in /proc/[0-9]*; do
  [ "$(stat -c %u "$d" 2>/dev/null)" = "$me" ] || continue
  { cat "$d/comm"; tr '\0' '\n' < "$d/cmdline" | head -n 2; } 2>/dev/null | while IFS= read -r w; do
    case ${w##*/} in ` + strings.Join(names, "|") + `) echo "${w##*/} ${d#/proc/}"; break ;; esac
  done
done
true`
	if l.win() {
		script = `foreach ($n in ` + l.quoteAll(names) + `) {
    tasklist /V /FO CSV /NH /FI "IMAGENAME eq $n.exe" /FI "USERNAME eq $env:USERDOMAIN\$env:USERNAME" | ForEach-Object {
        if ($_ -match '^"([^"]+)","(\d+)"') { $name = $Matches[1] -replace '\.exe$', ''; "$name` + "`t" + `$($Matches[2])" }
    }
}
exit 0`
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
