package session_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
)

// The test binary plays fomo-agents too, so the PowerShell launcher runs for real against a program on its path: a copy of
// this binary named fomo-agents.exe answers `hook`, `model` and `run` from the files of the folder in D.
func TestMain(m *testing.M) {
	if strings.EqualFold(filepath.Base(os.Args[0]), "fomo-agents.exe") {
		os.Exit(agentsStub(os.Args[1:]))
	}
	if strings.EqualFold(filepath.Base(os.Args[0]), "model-use.exe") {
		os.Exit(reporterStub())
	}
	os.Exit(m.Run())
}

// reporterStub is model-use report: it logs its start, reads its input to the end, takes two seconds over its last report and
// logs it.
func reporterStub() int {
	dir := os.Getenv("D")
	say := func(line string) {
		log, _ := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		log.WriteString(line + "\n")
		log.Close()
	}
	say("reporter-start")
	io.Copy(io.Discard, os.Stdin)
	time.Sleep(2 * time.Second)
	say("reporter-final")
	return 0
}

// agentsStub: `hook NAME --config F` prints the NAME= line of F (and a warning for an other_NAME= line, as the real tool does
// for a hook declared for the other system only); `model` prints $D\model; `run` logs its arguments, folder and environment.
func agentsStub(args []string) int {
	dir := os.Getenv("D")
	switch args[0] {
	case "hook":
		data, _ := os.ReadFile(args[3])
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
			switch {
			case strings.HasPrefix(line, args[1]+"="):
				os.Stdout.WriteString(strings.TrimPrefix(line, args[1]+"=") + "\n")
				return 0
			case strings.HasPrefix(line, "other_"+args[1]+"="):
				os.Stderr.WriteString("fomo-agents: warning: the " + args[1] + " hook is declared for linux only, so it does not run on windows\n")
			}
		}
		os.Stdout.WriteString("\n")
	case "model":
		data, _ := os.ReadFile(filepath.Join(dir, "model"))
		os.Stdout.Write(data)
	case "run":
		cwd, _ := os.Getwd()
		os.WriteFile(filepath.Join(dir, "run-args"), []byte(strings.Join(args, "\n")+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "run-env"), []byte(strings.Join(os.Environ(), "\n")+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "run-cwd"), []byte(cwd), 0o644)
		for _, name := range []string{"claude", "fd"} { // which program of each name the harness's path finds
			found, _ := exec.LookPath(name)
			os.WriteFile(filepath.Join(dir, "run-"+name), []byte(found), 0o644)
		}
		log, _ := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		log.WriteString("run\n")
		log.Close()
		for i := 0; i < 600; i++ { // a held harness runs until the test removes its file
			if _, err := os.Stat(filepath.Join(dir, "harness-hold")); err != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		code, _ := os.ReadFile(filepath.Join(dir, "harness-exit"))
		n, _ := strconv.Atoi(strings.TrimSpace(string(code)))
		return n
	}
	return 0
}

// psWorld is a target: a folder holding the stub, the launcher, two product clones with their factory.toml, the first prompt, the
// model file and the placed skill's format file.
type psWorld struct {
	t                *testing.T
	pwsh, root, d    string
	script           string
	cloneA, cloneB   string
	prompt, progress string
}

const quirkyPrompt = "Go \"now\" with $HOME and $(New-Item owned.txt) it's `done`\r\nsecond line"

func newPSWorld(t *testing.T) *psWorld {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell 7 (pwsh) is not installed here, so the Windows launcher was not run")
	}
	// A runner's temp folder may be an 8.3 short path; PowerShell reports the long one.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &psWorld{t: t, pwsh: pwsh, root: root, d: filepath.Join(root, "stub"), cloneA: filepath.Join(root, "clone a"), cloneB: filepath.Join(root, "clone b")}
	self, _ := os.Executable()
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	w.write(filepath.Join(w.d, "fomo-agents.exe"), string(data))
	for _, clone := range []string{w.cloneA, w.cloneB} {
		w.write(filepath.Join(clone, ".fomo", "skills", "efiongs-fomo-linear", "references", "needs-you-format.md"), "FORMAT TEXT")
	}
	w.write(filepath.Join(w.d, "model"), "openai/gpt-6:high")
	w.write(filepath.Join(w.root, "model.env"), "# a comment\nCLAUDE_CODE_OAUTH_TOKEN=tok-secret-1\nOPENAI_API_KEY=key with spaces $x\n")
	w.prompt = filepath.Join(root, "prompts", "a-plan.txt")
	w.write(w.prompt, quirkyPrompt)
	w.progress = filepath.Join(root, "progress-token.json")
	w.script = filepath.Join(root, "fomo-session.ps1")
	w.write(w.script, session.WindowsLauncherScript(session.WindowsSettings{ModelFile: filepath.Join(root, "model.env"), Temp: filepath.Join(root, "it's tmp"),
		PathFirst: []string{w.d}}))
	// Each hook logs its name, FOMO_PLACE and folder; a hook's environment is kept to show it holds no model value.
	w.hooks(w.cloneA, "a", "")
	w.hooks(w.cloneB, "b", "")
	return w
}

// hooks writes a clone's factory.toml for the stub: its two hooks, and extra lines.
func (w *psWorld) hooks(clone, name, extra string) {
	log := func(what string) string {
		return `Add-Content -LiteralPath "$env:D\log" -Value "` + what + ` ` + name + ` $env:FOMO_PLACE $((Get-Location).Path)"; Get-ChildItem env: | ForEach-Object { "$($_.Name)=$($_.Value)" } | Set-Content -LiteralPath "$env:D\env-` + what + `-` + name + `"`
	}
	w.write(filepath.Join(clone, "factory.toml"), "session_before="+log("before")+extra+"\nsession_after="+log("after")+"\n")
}

func (w *psWorld) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		w.t.Fatal(err)
	}
}

func (w *psWorld) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(w.d, name))
	return strings.ReplaceAll(string(data), "\r", "")
}

// run starts the launcher as dev-pod's ssh line does and returns its exit status and what it said on stderr.
func (w *psWorld) run(harness string, extra ...string) (int, string) {
	args := append([]string{"-NoProfile", "-File", w.script, harness, "-PromptFile", w.prompt, "-Products", "a:.=" + w.cloneA + "|b:.=" + w.cloneB}, extra...)
	cmd := exec.Command(w.pwsh, args...)
	cmd.Env = append(os.Environ(), "D="+w.d, "HOME="+filepath.Join(w.root, "home"), "USERPROFILE="+filepath.Join(w.root, "home"), "OPENAI_API_KEY=", "CLAUDE_CODE_OAUTH_TOKEN=")
	cmd.Dir = w.root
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

// Claims 4, 5, 11 and 12 on Windows: session_before of each product runs in its own clone, in the order given, before the
// harness; the harness starts in --cwd with the progress token's file in its environment; session_after follows in reverse order;
// each hook is a process of its own with FOMO_PLACE=target and holds no model value; the first prompt reaches the harness as one
// argument, unchanged, run by no shell; the model file is the harness's only.
func TestTheWindowsLauncherRunsEachProductsHooksAroundTheHarness(t *testing.T) {
	w := newPSWorld(t)
	if code, errs := w.run("claude", "-Cwd", w.cloneB, "-ProgressToken", w.progress); code != 0 || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	want := "before a target " + w.cloneA + "\nbefore b target " + w.cloneB + "\nrun\nafter b target " + w.cloneB + "\nafter a target " + w.cloneA + "\n"
	if log := w.read("log"); log != want {
		t.Errorf("log %q, want %q", log, want)
	}
	args := w.read("run-args")
	wantArgs := "run\nclaude\n--\n--permission-mode\nauto\n--append-system-prompt\nFORMAT TEXT\n--disallowedTools=AskUserQuestion\n" + strings.ReplaceAll(quirkyPrompt, "\r", "") + "\n"
	if args != wantArgs {
		t.Errorf("the harness got %q, want %q", args, wantArgs)
	}
	if _, err := os.Stat(filepath.Join(w.root, "owned.txt")); err == nil {
		t.Error("the owner's words were run")
	}
	if cwd := w.read("run-cwd"); cwd != w.cloneB {
		t.Errorf("the harness started in %q, not %q", cwd, w.cloneB)
	}
	runEnv := w.read("run-env")
	for _, line := range []string{"FOMO_PROGRESS_TOKEN_FILE=" + w.progress, "TEMP=" + filepath.Join(w.root, "it's tmp"), "CLAUDE_CODE_OAUTH_TOKEN=tok-secret-1", "OPENAI_API_KEY=key with spaces $x"} {
		if !strings.Contains(runEnv, "\n"+line+"\n") && !strings.HasPrefix(runEnv, line+"\n") {
			t.Errorf("the harness's environment lacks %q", line)
		}
	}
	for _, hook := range []string{"before-a", "before-b", "after-a", "after-b"} {
		if e := w.read("env-" + hook); strings.Contains(e, "tok-secret-1") || strings.Contains(e, "key with spaces") || strings.Contains(e, "FOMO_PROGRESS_TOKEN_FILE=") && !strings.Contains(e, w.progress) {
			t.Errorf("hook %s holds a model value: %q", hook, e)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(w.root, "home", ".fomo", "session-harness")); strings.TrimSpace(string(data)) != "claude" {
		t.Errorf("the harness file says %q", data)
	}
}

// Claims 3 and 11: a failing hook, a hook missing for this system and a clone that is gone each give one warning and the
// session goes on; a harness that fails still gets session_after, and the launcher's exit is the harness's.
func TestAFailingHookOnlyWarnsAndSessionAfterRunsWhenTheWindowsHarnessFails(t *testing.T) {
	w := newPSWorld(t)
	w.hooks(w.cloneA, "a", "; exit 7")
	w.write(filepath.Join(w.cloneB, "factory.toml"), "other_session_before=echo no\n")
	w.write(filepath.Join(w.d, "harness-exit"), "3")
	code, errs := w.run("claude")
	if code != 3 {
		t.Errorf("exit %d, want the harness's 3", code)
	}
	if log := w.read("log"); log != "before a target "+w.cloneA+"\nrun\nafter a target "+w.cloneA+"\n" {
		t.Errorf("log %q", log)
	}
	if n := strings.Count(errs, "the session_before hook of a:. failed (exit 7)"); n != 1 {
		t.Errorf("the failing hook warned %d times: %q", n, errs)
	}
	if n := strings.Count(errs, "the session_before hook is declared for linux only"); n != 1 {
		t.Errorf("the hook declared for the other system warned %d times: %q", n, errs)
	}
	os.RemoveAll(w.cloneB)
	os.Remove(filepath.Join(w.d, "log"))
	if code, errs := w.run("claude"); code != 3 || strings.Count(errs, "the clone "+w.cloneB+" does not exist") != 2 {
		t.Errorf("a clone that is gone: exit %d, %q", code, errs)
	}
}

// Claim 6: none of the launcher's variables has the name of one of its parameters, ignoring case: PowerShell makes them one,
// so a loop variable called $products would overwrite -Products.
func TestNoVariableOfTheWindowsLauncherSharesAParameterName(t *testing.T) {
	w := newPSWorld(t)
	script := `$t = $null; $e = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$t, [ref]$e)
if ($e.Count) { $e | ForEach-Object { $_.Message }; exit 1 }
$params = $ast.ParamBlock.Parameters | ForEach-Object { $_.Name.VariablePath.UserPath }
$assigned = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.AssignmentStatementAst] }, $true) | ForEach-Object { $_.Left.Extent.Text.TrimStart('$') }
$loops = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.ForEachStatementAst] }, $true) | ForEach-Object { $_.Variable.VariablePath.UserPath }
$inner = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.FunctionDefinitionAst] }, $true) | ForEach-Object { $_.Parameters | ForEach-Object { $_.Name.VariablePath.UserPath } }
"params: $($params -join ',')"
foreach ($name in @($assigned) + @($loops) + @($inner)) { if ($name -and ($params | Where-Object { $_ -ieq $name })) { "clash: $name" } }`
	checker := filepath.Join(w.root, "check.ps1")
	w.write(checker, script)
	out, err := exec.Command(w.pwsh, "-NoProfile", "-File", checker, w.script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	text := string(out)
	if !strings.Contains(text, "params: Harness,PromptFile,Products,Cwd,ProgressToken") || strings.Contains(text, "clash:") {
		t.Errorf("the parameters and variables are: %s", text)
	}
}

// Claim 4 on Windows (run by the platform job): the pinned folders come before every path_first folder and the machine's path, and
// path_first keeps its order (the first listed is first on Windows). The stub's `run` reports which claude and fd it finds.
func TestThePinnedFoldersComeBeforeEveryPathFirstFolderInTheWindowsLauncher(t *testing.T) {
	w := newPSWorld(t)
	dirs := map[string]string{}
	for _, name := range []string{"pinned-bin", "pinned-npm", "first-a", "first-b"} {
		dirs[name] = filepath.Join(w.root, name)
		w.write(filepath.Join(dirs[name], "keep"), "")
	}
	for _, f := range []string{"pinned-npm/claude.exe", "first-a/claude.exe", "first-b/claude.exe", "first-a/fd.exe", "first-b/fd.exe"} {
		w.write(filepath.Join(w.root, f), "")
	}
	w.write(filepath.Join(w.d, "claude.exe"), "") // on the machine's own path
	w.write(w.script, session.WindowsLauncherScript(session.WindowsSettings{ModelFile: filepath.Join(w.root, "model.env"), Temp: filepath.Join(w.root, "tmp"),
		PathFirst: []string{dirs["first-a"], dirs["first-b"], w.d}, ToolsFirst: []string{dirs["pinned-bin"], dirs["pinned-npm"]}}))
	if code, errs := w.run("claude"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := w.read("run-claude"); !strings.EqualFold(strings.TrimSpace(got), filepath.Join(dirs["pinned-npm"], "claude.exe")) {
		t.Errorf("claude runs from %q", got)
	}
	if got := w.read("run-fd"); !strings.EqualFold(strings.TrimSpace(got), filepath.Join(dirs["first-a"], "fd.exe")) {
		t.Errorf("fd runs from %q: the order of path_first changed", got)
	}
}

// Claim 1 on Windows, and only this: the reporter is not ended with the launcher. pwsh is killed while the harness (a process of
// its own) still runs; the reporter's input closes with pwsh, so it sends its slow last report and goes. Ctrl-C, a closed tab and
// an ended ssh session are tried on the real account.
func TestTheWindowsReporterOutlivesAKilledLauncherAndSendsItsLastReport(t *testing.T) {
	w := newPSWorld(t)
	self, _ := os.Executable()
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	w.write(filepath.Join(w.d, "model-use.exe"), string(data))
	w.write(filepath.Join(w.d, "harness-hold"), "")
	w.write(w.progress, "token-secret")
	w.write(w.script, session.WindowsLauncherScript(session.WindowsSettings{ModelFile: filepath.Join(w.root, "model.env"), Temp: filepath.Join(w.root, "tmp"),
		ReportDir: filepath.Join(w.root, "reporter"), PathFirst: []string{w.d}}))
	args := []string{"-NoProfile", "-File", w.script, "claude", "-PromptFile", w.prompt, "-Products", "a:.=" + w.cloneA, "-ProgressToken", w.progress, "-Report"}
	cmd := exec.Command(w.pwsh, args...)
	cmd.Env = append(os.Environ(), "D="+w.d, "HOME="+filepath.Join(w.root, "home"), "USERPROFILE="+filepath.Join(w.root, "home"))
	cmd.Dir = w.root
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 300; i++ {
			if ok() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("gave up waiting for %s; log %q", what, w.read("log"))
	}
	wait("the harness", func() bool { return strings.Contains(w.read("log"), "run\n") })
	cmd.Process.Kill()
	cmd.Wait()
	wait("the last report", func() bool { return strings.Contains(w.read("log"), "reporter-final") })
	os.Remove(filepath.Join(w.d, "harness-hold"))
	if log := w.read("log"); !strings.HasPrefix(log, "reporter-start\nbefore a target ") || strings.Contains(log, "after a") {
		t.Errorf("log %q", log)
	}
	if _, err := os.Stat(w.progress); err != nil {
		t.Errorf("a killed launcher deleted the token file: %v", err)
	}
}

// With -Report and no reporter that could start (no model-use here), a normal end still deletes the Factory's token file; a
// caller's own token (no -Report) stays.
func TestTheWindowsLauncherDeletesTheFactorysTokenWhenNoReporterStarted(t *testing.T) {
	w := newPSWorld(t)
	w.write(w.script, session.WindowsLauncherScript(session.WindowsSettings{ModelFile: filepath.Join(w.root, "model.env"), Temp: filepath.Join(w.root, "tmp"),
		ReportDir: filepath.Join(w.root, "reporter"), PathFirst: []string{w.d}}))
	for _, report := range []bool{false, true} {
		w.write(w.progress, "token-secret")
		extra := []string{"-ProgressToken", w.progress}
		if report {
			extra = append(extra, "-Report")
		}
		code, errs := w.run("claude", extra...)
		_, err := os.Stat(w.progress)
		if code != 0 || strings.Contains(errs, "model use is not reported") != report || (err == nil) == report {
			t.Errorf("-Report %v: exit %d, %q, token file left: %v", report, code, errs, err == nil)
		}
	}
}
