package session_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// shWorld is a HOME with the first prompt, a clone with a factory.toml's hooks (the stub below answers for it), the model
// file, and stand-ins for fomo-agents and opencode that log what they were started with. The launcher runs for real in sh.
type shWorld struct {
	t                  *testing.T
	sh, home, clone, d string
	script             string
}

const stubAgents = `#!/bin/sh
# hook NAME: the command text in $D/hook-NAME; model HARNESS: $D/model; run HARNESS -- ARGS: logs them, then does what $D/harness says.
case $1 in
  # A product's own hook file beside its factory.toml, else the shared one.
  hook) { true >&4; } 2>/dev/null && echo "hook lookup holds fd 4" >> "$D/fd4"; own=$(dirname "$4")/hook-$2; if [ -f "$own" ]; then cat "$own"; elif [ -f "$D/hook-$2" ]; then cat "$D/hook-$2"; fi; exit 0 ;;
  model) cat "$D/model"; exit 0 ;;
  run)
    echo run >> "$D/log"
    printf '%s\n' "$@" > "$D/run-args"
    env > "$D/run-env"
    echo started > "$D/started"
    . "$D/harness" ;;
esac
`

func newShWorld(t *testing.T, modelFile string) *shWorld {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is not installed here, so the pod's launcher was not run")
	}
	d := t.TempDir()
	w := &shWorld{t: t, sh: sh, home: filepath.Join(d, "home"), clone: filepath.Join(d, "clone"), d: filepath.Join(d, "stub")}
	for _, dir := range []string{filepath.Join(w.home, ".fomo"), filepath.Join(w.clone, ".fomo/skills/efiongs-fomo-linear/references"), w.d} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.write(filepath.Join(w.clone, ".fomo/skills/efiongs-fomo-linear/references/needs-you-format.md"), "FORMAT TEXT")
	w.write(filepath.Join(w.home, ".fomo/session-prompt.txt"), `Go "now" with $HOME and $(touch `+filepath.ToSlash(filepath.Join(d, "owned"))+`) it's`)
	w.write(filepath.Join(w.d, "model"), "openai/gpt-6:high")
	w.write(filepath.Join(w.d, "harness"), "exit 0")
	w.write(filepath.Join(w.d, "fomo-agents"), stubAgents)
	w.write(filepath.Join(w.d, "opencode"), "#!/bin/sh\necho openai/gpt-6\n")
	if modelFile != "" {
		modelFile = filepath.ToSlash(filepath.Join(d, "model.env"))
		w.write(modelFile, "# a comment\nCLAUDE_CODE_OAUTH_TOKEN=tok-secret-1\nOPENAI_API_KEY=key with spaces $x\n")
	}
	w.script = filepath.Join(d, "fomo-session")
	w.write(w.script, session.LauncherScript(session.LauncherSettings{Clone: filepath.ToSlash(w.clone), ModelFile: modelFile, ToolsDir: filepath.ToSlash(filepath.Join(d, "no-tools"))}))
	// the hooks: each logs its own name and environment
	for _, name := range []string{"session_before", "session_after"} {
		w.write(filepath.Join(w.d, "hook-"+name), `echo `+name+` >> "$D/log"; echo "place=$FOMO_PLACE" >> "$D/log"; env > "$D/env-`+name+`"`)
	}
	return w
}

func (w *shWorld) write(path, text string) {
	w.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		w.t.Fatal(err)
	}
}

func (w *shWorld) env() []string {
	return append(os.Environ(), "HOME="+w.home, "D="+filepath.ToSlash(w.d), "PATH="+filepath.ToSlash(w.d)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// shPath is a folder as sh puts it on its colon-separated path: Git for Windows' sh reads "C:/x" as two entries, so on Windows
// the drive becomes "/c/x".
func shPath(p string) string {
	if runtime.GOOS == "windows" && len(p) > 2 && p[1] == ':' {
		return "/" + strings.ToLower(p[:1]) + p[2:]
	}
	return p
}

func (w *shWorld) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(w.d, name))
	return strings.ReplaceAll(string(data), "\r", "")
}

// run starts the launcher with the harness and returns its exit status and what it said on stderr.
func (w *shWorld) run(harness string) (int, string) {
	cmd := exec.Command(w.sh, filepath.ToSlash(w.script), harness)
	cmd.Env = w.env()
	var errs strings.Builder
	cmd.Stderr = &errs
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), errs.String()
	} else if err != nil {
		w.t.Fatal(err)
	}
	return 0, errs.String()
}

// Claims 6, 7, 8 and 9: session_before runs, then the harness, then session_after, each as its own process with
// FOMO_PLACE=pod; the model file's values are in the harness's environment and in no hook's; the harness file names the
// harness; each harness starts through `fomo-agents run` with its flags and the first prompt as one argument, unchanged and
// run by no shell; OpenCode is stopped when its list lacks the model of factory.toml; a checkout without the placed skills
// stops with the command that places them.
func TestTheLauncherRunsTheHooksAroundEachHarnessWithTheModelFileForTheHarnessOnly(t *testing.T) {
	for _, c := range []struct{ harness, flags string }{
		{"claude", "run\nclaude\n--\n--permission-mode\nauto\n--append-system-prompt\nFORMAT TEXT\n--disallowedTools=AskUserQuestion\n"},
		{"pi", "run\npi\n--\n--approve\n--append-system-prompt\nFORMAT TEXT\n"},
		{"opencode", "run\nopencode\n--\n--standalone\n--prompt\n"},
	} {
		t.Run(c.harness, func(t *testing.T) {
			w := newShWorld(t, "model.env")
			if code, errs := w.run(c.harness); code != 0 || errs != "" {
				t.Fatalf("exit %d: %s", code, errs)
			}
			if log := w.read("log"); log != "session_before\nplace=pod\nrun\nsession_after\nplace=pod\n" {
				t.Errorf("the order is %q", log)
			}
			args := w.read("run-args")
			if !strings.HasPrefix(args, c.flags) || !strings.HasSuffix(args, `Go "now" with $HOME and $(touch `+filepath.ToSlash(filepath.Join(filepath.Dir(w.home), "owned"))+`) it's`+"\n") {
				t.Errorf("the harness got %q", args)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(w.home), "owned")); err == nil {
				t.Error("the owner's words were run by a shell")
			}
			runEnv := w.read("run-env")
			if !strings.Contains(runEnv, "CLAUDE_CODE_OAUTH_TOKEN=tok-secret-1\n") || !strings.Contains(runEnv, "OPENAI_API_KEY=key with spaces $x\n") {
				t.Errorf("the model file did not reach the harness: %q", runEnv)
			}
			for _, hook := range []string{"env-session_before", "env-session_after"} {
				if e := w.read(hook); strings.Contains(e, "tok-secret-1") || strings.Contains(e, "OPENAI_API_KEY") || !strings.Contains(e, "FOMO_PLACE=pod") {
					t.Errorf("%s holds a model value or lacks FOMO_PLACE: %q", hook, e)
				}
			}
			if got := w.read(filepath.ToSlash(filepath.Join("..", "home", ".fomo", "session-harness"))); got != c.harness+"\n" {
				t.Errorf("the harness file says %q", got)
			}
		})
	}
	t.Run("stops", func(t *testing.T) {
		w := newShWorld(t, "")
		w.write(filepath.Join(w.d, "model"), "openai/other:high")
		if code, errs := w.run("opencode"); code != 1 || !strings.Contains(errs, "OpenCode does not list openai/other") || w.read("log") != "" {
			t.Errorf("a model the list lacks: exit %d, %q, log %q", code, errs, w.read("log"))
		}
		os.RemoveAll(filepath.Join(w.clone, ".fomo"))
		if code, errs := w.run("claude"); code != 1 || !strings.Contains(errs, "place it with: fomo-agents install") || w.read("log") != "" {
			t.Errorf("no placed skills: exit %d, %q", code, errs)
		}
		if code, errs := w.run("emacs"); code != 2 || !strings.Contains(errs, "unknown harness") {
			t.Errorf("an unknown harness: exit %d, %q", code, errs)
		}
	})
}

// Claim 6: a failing hook only warns and the session goes on; session_after runs once however the harness ends, and the
// launcher's own exit is the harness's.
func TestAFailingHookOnlyWarnsAndSessionAfterRunsWhenTheHarnessFails(t *testing.T) {
	w := newShWorld(t, "")
	w.write(filepath.Join(w.d, "hook-session_before"), "echo session_before >> \"$D/log\"; exit 7")
	w.write(filepath.Join(w.d, "hook-session_after"), "echo session_after >> \"$D/log\"; exit 9")
	w.write(filepath.Join(w.d, "harness"), "exit 3")
	code, errs := w.run("claude")
	if code != 3 || w.read("log") != "session_before\nrun\nsession_after\n" {
		t.Errorf("exit %d, log %q", code, w.read("log"))
	}
	if !strings.Contains(errs, "the session_before hook failed (exit 7)") || !strings.Contains(errs, "the session_after hook failed (exit 9)") {
		t.Errorf("the warnings are %q", errs)
	}
	os.Remove(filepath.Join(w.d, "hook-session_before"))
	os.Remove(filepath.Join(w.d, "hook-session_after"))
	w.write(filepath.Join(w.d, "log"), "")
	if code, errs := w.run("pi"); code != 3 || errs != "" || w.read("log") != "run\n" {
		t.Errorf("a product with no hooks: exit %d, %q, log %q", code, errs, w.read("log"))
	}
}

// Claim 6: a TERM, INT or HUP to the launcher while the harness runs stops the harness and still runs session_after, once.
func TestASignalToTheLauncherStopsTheHarnessAndStillRunsSessionAfterOnce(t *testing.T) {
	for _, sig := range []string{"TERM", "HUP"} {
		t.Run(sig, func(t *testing.T) {
			w := newShWorld(t, "")
			w.write(filepath.Join(w.d, "harness"), "while :; do sleep 1; done")
			// A driver sh starts the launcher, waits for the harness, signals the launcher and reports its status.
			driver := filepath.Join(filepath.Dir(w.script), "driver")
			w.write(driver, `sh "$1" claude </dev/null 2>"$D/err" &
pid=$!
i=0; while [ ! -f "$D/started" ] && [ $i -lt 100 ]; do sleep 0.2; i=$((i+1)); done
kill -s `+sig+` $pid
wait $pid
echo "status=$?" >> "$D/log"
`)
			cmd := exec.Command(w.sh, filepath.ToSlash(driver), filepath.ToSlash(w.script))
			cmd.Env = w.env()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			want := map[string]string{"TERM": "143", "HUP": "129"}[sig]
			if log := w.read("log"); log != "session_before\nplace=pod\nrun\nsession_after\nplace=pod\nstatus="+want+"\n" {
				t.Errorf("log %q, stderr %q", log, w.read("err"))
			}
		})
	}
}

// An interrupt of a launcher that runs in the foreground, as in a terminal, stops the harness and runs session_after once
// too. (A background job ignores INT, so the driver above cannot send one.)
func TestAnInterruptToAForegroundLauncherRunsSessionAfterOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Go cannot send an interrupt to a process on Windows; the Linux job runs this test")
	}
	w := newShWorld(t, "")
	w.write(filepath.Join(w.d, "harness"), "while :; do sleep 1; done")
	cmd := exec.Command(w.sh, w.script, "claude")
	cmd.Env = w.env()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && w.read("started") == ""; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	cmd.Process.Signal(os.Interrupt)
	err := cmd.Wait()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 130 || w.read("log") != "session_before\nplace=pod\nrun\nsession_after\nplace=pod\n" {
		t.Errorf("%v, log %q", err, w.read("log"))
	}
}

// Claims 4, 5, 11, 12 on Linux and macOS targets: the launcher placed for a target takes the products' clones, the folder to
// start in and the progress token's file on its command line; session_before of each product runs in its own clone in the
// order given with FOMO_PLACE=target, a failing one warns by its product's name and the harness still starts, the harness
// starts in --cwd and exits with a failure, and session_after then runs in reverse order.
func TestTheTargetLauncherRunsEachProductsHooksInOrderInItsOwnClone(t *testing.T) {
	w := newShWorld(t, "model.env")
	other := filepath.Join(filepath.Dir(w.clone), "other clone")
	for _, dir := range []string{w.clone, other} {
		if err := os.MkdirAll(filepath.Join(dir, ".fomo/skills/efiongs-fomo-linear/references"), 0o755); err != nil {
			t.Fatal(err)
		}
		w.write(filepath.Join(dir, ".fomo/skills/efiongs-fomo-linear/references/needs-you-format.md"), "FORMAT TEXT")
	}
	for name, dir := range map[string]string{"one": w.clone, "two": other} {
		fail := ""
		if name == "one" {
			fail = "; exit 7"
		}
		for _, hook := range []string{"session_before", "session_after"} {
			w.write(filepath.Join(dir, "hook-"+hook), `echo `+hook+` `+name+` "$FOMO_PLACE $(basename "$(pwd)")" >> "$D/log"`+fail)
		}
	}
	os.Remove(filepath.Join(w.d, "hook-session_before"))
	os.Remove(filepath.Join(w.d, "hook-session_after"))
	w.write(filepath.Join(w.d, "harness"), "pwd > \"$D/run-cwd\"; exit 3")
	script := filepath.Join(filepath.Dir(w.script), "target-fomo-session")
	w.write(script, session.LauncherScript(session.LauncherSettings{ModelFile: filepath.ToSlash(filepath.Join(filepath.Dir(w.script), "model.env")), Place: session.PlaceTarget,
		ToolsDir: filepath.ToSlash(filepath.Join(filepath.Dir(w.script), "no-tools")), PathFirst: []string{filepath.ToSlash(w.d)}}))
	prompt := filepath.ToSlash(filepath.Join(w.home, ".fomo/session-prompt.txt"))
	cmd := exec.Command(w.sh, filepath.ToSlash(script), "claude", "--prompt-file", prompt, "--product", "a:.="+filepath.ToSlash(w.clone), "--product", "b:.="+filepath.ToSlash(other),
		"--cwd", filepath.ToSlash(other), "--progress-token", "/tokens/progress.json")
	cmd.Env = w.env()
	var errs strings.Builder
	cmd.Stderr = &errs
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 {
		t.Fatalf("the launcher exits with the harness's 3: %v", err)
	}
	c, o := "clone", "other clone"
	want := "session_before one target " + c + "\nsession_before two target " + o + "\nrun\nsession_after two target " + o + "\nsession_after one target " + c + "\n"
	if log := w.read("log"); log != want {
		t.Errorf("log %q, want %q", log, want)
	}
	if n := strings.Count(errs.String(), "the session_before hook of a:. failed (exit 7)"); n != 1 || strings.Contains(errs.String(), "of b:.") {
		t.Errorf("warnings %q", errs.String())
	}
	if cwd := strings.TrimSpace(w.read("run-cwd")); !strings.HasSuffix(cwd, "other clone") {
		t.Errorf("the harness started in %q", cwd)
	}
	if !strings.Contains(w.read("run-env"), "FOMO_PROGRESS_TOKEN_FILE=/tokens/progress.json\n") {
		t.Errorf("the progress token's file is not in the harness's environment")
	}
}

// Claim 4 (the launcher itself): the pinned folders an account's tools live in come before every path_first folder and before the
// machine's own path, so the pinned harness is the one a session runs; the path_first folders keep their order (the last listed is
// first on Linux). The launcher runs for real in sh.
func TestThePinnedFoldersComeBeforeEveryPathFirstFolderInTheLauncher(t *testing.T) {
	w := newShWorld(t, "")
	root := filepath.Dir(w.clone)
	dirs := map[string]string{}
	for _, name := range []string{"pinned-bin", "pinned-npm", "first-a", "first-b"} {
		dirs[name] = shPath(filepath.ToSlash(filepath.Join(root, name)))
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"pinned-npm/claude", "first-a/claude", "first-b/claude", "first-a/fd", "first-b/fd"} {
		w.write(filepath.Join(root, f), "#!/bin/sh\n")
	}
	w.write(filepath.Join(w.d, "claude"), "#!/bin/sh\n") // on the machine's own path
	w.write(filepath.Join(w.d, "harness"), "command -v claude > \"$D/which-claude\"\ncommand -v fd > \"$D/which-fd\"\nexit 0")
	w.write(w.script, session.LauncherScript(session.LauncherSettings{Clone: filepath.ToSlash(w.clone), ToolsDir: filepath.ToSlash(filepath.Join(root, "no-tools")), Place: session.PlaceTarget,
		PathFirst: []string{dirs["first-a"], dirs["first-b"]}, ToolsFirst: []string{dirs["pinned-bin"], dirs["pinned-npm"]}}))
	if code, errs := w.run("claude"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := strings.TrimSpace(w.read("which-claude")); got != dirs["pinned-npm"]+"/claude" {
		t.Errorf("claude runs from %q", got)
	}
	if got := strings.TrimSpace(w.read("which-fd")); got != dirs["first-b"]+"/fd" {
		t.Errorf("fd runs from %q: the order of path_first changed", got)
	}
}
