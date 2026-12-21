package target

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// CheckHarnesses runs each harness as the launcher would find it (the launcher's own path lines, the account's path_first
// folders after the pinned ones) and stops the set-up when one is at another version than its pin or is a program from outside
// the target's tools folder: a session would run it.
func CheckHarnesses(ctx context.Context, q InstallRequest) error {
	tools, err := q.tools()
	if err != nil {
		return err
	}
	l := layout{q.Remote, tools}
	pinned := PinnedFolders(q.Remote, tools)
	var harnesses []string // the npm packages are the harnesses, run by the names the pin file gives them
	for _, t := range tools {
		if t.Npm != "" {
			harnesses = append(harnesses, t.Name)
		}
	}
	var script string
	if l.win() {
		script = session.WindowsPathLines(session.WindowsSettings{PathFirst: q.Remote.Target.PathFirst, ToolsFirst: pinned}) + `
foreach ($h in ` + l.quoteAll(harnesses) + `) {
    $c = Get-Command $h -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    $v = if ($c) { & $c.Source --version 2>&1 | Select-Object -First 1 }
    "$h` + "`t" + `$(if ($c) { $c.Source })` + "`t" + `$v"
}`
	} else {
		script = session.PathLines(session.LauncherSettings{PathFirst: q.Remote.Target.PathFirst, ToolsFirst: pinned}) + `
for h in ` + strings.Join(harnesses, " ") + `; do
  p=$(command -v "$h" 2>/dev/null) || p=
  v=; [ -z "$p" ] || v=$("$p" --version 2>&1 | head -n 1)
  printf '%s\t%s\t%s\n' "$h" "$p" "$v"
done`
	}
	out, err := q.Remote.Run(ctx, script, nil)
	if err != nil {
		return fmt.Errorf("the harnesses could not be run (%v)", err)
	}
	found := map[string][2]string{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if f := strings.Split(line, "\t"); len(f) == 3 {
			found[f[0]] = [2]string{strings.TrimSpace(f[1]), strings.TrimSpace(f[2])}
		}
	}
	for _, t := range tools {
		if t.Npm == "" {
			continue
		}
		file, version := found[t.Name][0], versionRe.FindString(found[t.Name][1])
		switch {
		case file == "":
			return fmt.Errorf("%s is not found on the path a session gets", t.Name)
		case !under(file, l.dir(), l.win()):
			return fmt.Errorf("%s on the path a session gets is %s, outside %s: the account's own copy would run", t.Name, file, l.dir())
		case version != t.Version:
			return fmt.Errorf("%s runs as version %q, the pin is %s", t.Name, version, t.Version)
		}
	}
	return nil
}

// under is whether file is in dir, written either way round and, on Windows, without regard to case.
func under(file, dir string, windows bool) bool {
	norm := func(s string) string {
		s = strings.TrimRight(strings.ReplaceAll(s, `\`, "/"), "/")
		if windows {
			s = strings.ToLower(s)
		}
		return s
	}
	return strings.HasPrefix(norm(file), norm(dir)+"/")
}
