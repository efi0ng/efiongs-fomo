package devpod_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// standInNpm does what NPM says at `view` and at `install --prefix`; an install links bin names as npm does.
const standInNpm = `#!/bin/sh
echo "$*" >>"$STAND/npm.log"
hang() { trap '' HUP INT TERM; sleep 60 & echo $! >"$STAND/child"; wait; }
if [ "$1" = view ]; then
  [ "$NPM" != silent ] || hang
  exit 0
fi
while [ $# -gt 1 ]; do [ "$1" != --prefix ] || prefix=$2; shift; done
pkg=${1%@*}; want=${1##*@}
mkdir -p "$prefix/lib/node_modules/$pkg/bin" "$prefix/bin"
case $pkg in *claude*) names=claude; out="$want (Claude Code)" ;; *) names="opencode opencode2"; out="opencode v$want" ;; esac
[ "$NPM" != wrong ] || out="opencode v0.0.1"
status=0; [ "$NPM" != exits ] || status=1
for name in $names; do
  if [ "$NPM" = partial ]; then : >"$prefix/lib/node_modules/$pkg/bin/$name"; else printf '#!/bin/sh\necho "%s"\nexit %s\n' "$out" $status >"$prefix/lib/node_modules/$pkg/bin/$name"; fi
  chmod 755 "$prefix/lib/node_modules/$pkg/bin/$name"
  ln -s "../lib/node_modules/$pkg/bin/$name" "$prefix/bin/$name"
done
case $NPM in fail) echo "npm error code ECONNRESET" >&2; exit 1 ;; slow) hang ;; esac
`

type pod struct{ dir, tools string }

// newPod is a harness folder as the image lays it out, holding each harness at the version given ("" leaves it out).
func newPod(t *testing.T, claude, opencode string) pod {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the script is a pod's: GNU timeout and mv")
	}
	dir := t.TempDir()
	p := pod{dir, filepath.Join(dir, "tools")}
	write(t, filepath.Join(dir, "node", "npm"), standInNpm)
	if err := os.MkdirAll(filepath.Join(p.tools, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []struct{ pkg, out, names string }{
		{"@anthropic-ai/claude-code", claude + " (Claude Code)", "claude"},
		{"@opencode/cli", "opencode v" + opencode, "opencode opencode2"},
	} {
		if strings.HasPrefix(h.out, " ") || h.out == "opencode v" {
			continue
		}
		for _, name := range strings.Fields(h.names) {
			write(t, filepath.Join(p.tools, "lib/node_modules", h.pkg, "bin", name), "#!/bin/sh\necho '"+h.out+"'\n")
			if err := os.Symlink("../lib/node_modules/"+h.pkg+"/bin/"+name, filepath.Join(p.tools, "bin", name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return p
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (p pod) run(t *testing.T, npm, script string) string {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	// this machine's own harnesses must not be found
	cmd.Env = []string{"PATH=/usr/bin:/bin", "NPM=" + npm, "STAND=" + p.dir, "HOME=" + p.dir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func (p pod) update(t *testing.T, npm, harness, want string, start, limit int) (lines []string) {
	t.Helper()
	pkg := map[string]string{"claude": "@anthropic-ai/claude-code", "opencode": "@opencode/cli"}[harness]
	script := devpod.HarnessUpdateScript(p.tools, filepath.Join(p.dir, "node"), pins.Tool{Name: harness, Npm: pkg, Version: want}, start, limit)
	for _, line := range strings.Split(p.run(t, npm, script), "\n") {
		if strings.HasPrefix(line, "note: ") || strings.HasPrefix(line, "warning: ") {
			lines = append(lines, line)
		}
	}
	return lines
}

// started is what a session on the pod starts: the name, found on the launcher's path.
func (p pod) started(t *testing.T, name string) string {
	return strings.TrimSpace(p.run(t, "", session.PathLines(session.LauncherSettings{ToolsDir: p.tools})+"\n"+name+" --version"))
}

func (p pod) npmCalls() string {
	text, _ := os.ReadFile(filepath.Join(p.dir, "npm.log"))
	return string(text)
}

// Claims: each harness's version is read from its own output form; an equal one downloads nothing; another one, older too,
// is what the launcher then starts, and the other harness stays as it was.
func TestAPodsHarnessIsBroughtToThePinnedVersionAndAnEqualOneDownloadsNothing(t *testing.T) {
	p := newPod(t, "2.1.10", "2.6.7")
	for _, h := range [][2]string{{"claude", "2.1.10"}, {"opencode", "2.6.7"}} {
		if lines := p.update(t, "", h[0], h[1], 5, 10); lines != nil || p.npmCalls() != "" {
			t.Errorf("%s at its pin: %v, npm %q", h[0], lines, p.npmCalls())
		}
	}
	if lines := p.update(t, "", "claude", "2.1.9", 5, 10); len(lines) != 1 || !strings.HasPrefix(lines[0], "note: claude was updated from 2.1.10 to the pinned 2.1.9") {
		t.Errorf("an older pin: %v", lines)
	}
	if claude, other := p.started(t, "claude"), p.started(t, "opencode"); claude != "2.1.9 (Claude Code)" || other != "opencode v2.6.7" {
		t.Errorf("the launcher starts %q and %q", claude, other)
	}
	p.update(t, "", "opencode", "2.6.8", 5, 10)
	if one, two := p.started(t, "opencode"), p.started(t, "opencode2"); one != "opencode v2.6.8" || two != one {
		t.Errorf("the launcher starts %q and %q", one, two)
	}
}

// Claims: a failed, partial, wrong, unsuccessfully exiting or too slow new version, and a registry that does not answer, leave the old version
// working, with one line; what hangs is killed with its children though it ignores signals. A pod without the harness gets none.
func TestAHarnessUpdateThatDoesNotCompleteKeepsTheOldVersion(t *testing.T) {
	for _, c := range []struct{ npm, say string }{
		{"silent", "the registry did not answer within 1 s"},
		{"slow", "the download did not finish within"},
		{"fail", "npm failed: npm error code ECONNRESET"},
		{"partial", "does not run"},
		{"wrong", "does not run (it prints 0.0.1)"},
		{"exits", "does not run (its --version fails)"}, // though it prints the pin
	} {
		p := newPod(t, "", "2.6.7")
		began := time.Now()
		lines := p.update(t, c.npm, "opencode", "2.6.8", 1, 3)
		if took := time.Since(began); took > 15*time.Second {
			t.Errorf("%s: took %v", c.npm, took)
		}
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "warning: ") || !strings.Contains(lines[0], "keeps 2.6.7") || !strings.Contains(lines[0], c.say) {
			t.Errorf("%s: %v", c.npm, lines)
		}
		if got := p.started(t, "opencode"); got != "opencode v2.6.7" {
			t.Errorf("%s: the launcher starts %q", c.npm, got)
		}
		if _, err := os.Stat(filepath.Join(p.tools, "lib/node_modules/@opencode/cli/.pinned/2.6.8")); !os.IsNotExist(err) {
			t.Errorf("%s: the new version's folder is left", c.npm)
		}
		if text, err := os.ReadFile(filepath.Join(p.dir, "child")); err == nil {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
			stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
			if err == nil && !strings.Contains(string(stat), ") Z ") {
				t.Errorf("%s: npm's child %d still runs", c.npm, pid)
			}
		}
	}
	p := newPod(t, "", "2.6.7")
	write(t, filepath.Join(p.tools, "lib/node_modules/@opencode/cli/bin/opencode"), "#!/bin/sh\necho broken\n")
	if lines := p.update(t, "", "opencode", "2.6.8", 1, 3); len(lines) != 1 || !strings.Contains(lines[0], "version cannot be read") {
		t.Errorf("an unreadable version: %v", lines)
	}
	if lines := p.update(t, "", "claude", "2.1.9", 1, 3); lines != nil || p.npmCalls() != "" {
		t.Errorf("a harness the pod lacks: %v, npm %q", lines, p.npmCalls())
	}
}

// Claims: on both routes only the session's harness is updated, before the workflow package; --latest runs the project's
// command instead; an update that fails does not stop `up`.
func TestUpUpdatesOnlyTheSessionsHarnessBeforeThePackageAndNotWithLatest(t *testing.T) {
	for _, hooked := range []bool{false, true} {
		for _, latest := range []bool{false, true} {
			r, d := hookRig(t)
			if !hooked {
				r.cfg.Commands.Setup = "setup-cmd"
			}
			r.cfg.Commands.Update["opencode"] = "update-opencode"
			before := r.pod.on
			r.pod.on = func(c call) (int, string, error) {
				if strings.Contains(c.command, "harness=") {
					return 1, "boom", nil
				}
				return before(c)
			}
			up, err := devpod.Bring(context.Background(), d, r.cfg, devpod.UpRequest{Plan: "p1", Harness: "opencode", Latest: latest, PublicKey: callerKey})
			if err != nil {
				t.Fatalf("hooked %v: %v", hooked, err)
			}
			calls := workCalls(r)
			update, pkg := indexOf(calls, "harness=", "opencode"), indexOf(calls, "factory.toml")
			if latest {
				if update >= 0 || indexOf(calls, "update-opencode") < 0 {
					t.Errorf("hooked %v, --latest: the pinned update at %d:\n%s", hooked, update, strings.Join(calls, "\n"))
				}
				continue
			}
			if update < 0 || update > pkg || strings.Contains(calls[update], "claude") || indexOf(calls[update+1:], "harness=") >= 0 {
				t.Errorf("hooked %v: the update is at %d of:\n%s", hooked, update, strings.Join(calls, "\n"))
			}
			if !strings.Contains(strings.Join(up.Warnings, "\n"), "opencode was not updated to the pinned") {
				t.Errorf("hooked %v: warnings %v", hooked, up.Warnings)
			}
		}
	}
}
