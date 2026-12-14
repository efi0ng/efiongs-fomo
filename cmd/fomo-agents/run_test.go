package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

const threeModels = `[agents]
package = "1.0.0"
[agents.claude]
model = "opus"
[agents.opencode]
model = "openai/good:high"
[agents.pi]
model = "openai/good:high"
`

// starts is a fake launch: it records each start and what the lock was while it ran, and answers code.
type starts struct {
	calls    []startCall
	code     int
	failWith error
	missing  map[string]bool // harness names the PATH does not have
}

type startCall struct {
	program  string
	args     []string
	lockFree bool
}

func (s *setup) fakeLaunch(lockFile string, st *starts) {
	s.e.launch = launchEnv{
		lookPath: func(name string) (string, error) {
			if st.missing[name] {
				return "", errors.New("not found")
			}
			return filepath.Join("/bin", name), nil
		},
		start: func(program string, args, environ []string) (int, error) {
			lock, err := agentproject.AcquireLock(lockFile, 100*time.Millisecond)
			if err == nil {
				lock.Release()
			}
			st.calls = append(st.calls, startCall{program, args, err == nil})
			return st.code, st.failWith
		},
	}
}

func (s setup) runCmd(args ...string) (stdout, stderr string, code int) {
	var out, errs bytes.Buffer
	own, passed := args, []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		own, passed = args[:i], args[i:]
	}
	line := append(append([]string{"run"}, own...), "--repo", s.repo)
	code = run(append(line, passed...), &out, &errs, s.e)
	return out.String(), errs.String(), code
}

// Claims 1 and 2: each harness gets its own arguments; a model in the passed arguments wins; none in factory.toml, none passed.
func TestHarnessArgsPerHarnessAndTheModelRule(t *testing.T) {
	root := filepath.Join("r", "p")
	plugin := filepath.Join(root, ".fomo")
	cases := []struct {
		name, harness, model string
		passed               []string
		want                 []string
	}{
		{"claude gets the plugin and the model", "claude", "opus", []string{"-p", "x"}, []string{"--plugin-dir", plugin, "--model", "opus", "-p", "x"}},
		{"claude, no model chosen", "claude", "", []string{"-p", "x"}, []string{"--plugin-dir", plugin, "-p", "x"}},
		{"claude, model passed", "claude", "opus", []string{"--model", "haiku"}, []string{"--plugin-dir", plugin, "--model", "haiku"}},
		{"claude, model= passed", "claude", "opus", []string{"--model=haiku", "-p", "x"}, []string{"--plugin-dir", plugin, "--model=haiku", "-p", "x"}},
		{"pi takes the level as written", "pi", "openai/good:high", []string{"-p", "ok"}, []string{"--model", "openai/good:high", "-p", "ok"}},
		{"pi, model passed", "pi", "openai/good", []string{"--model", "x"}, []string{"--model", "x"}},
		{"opencode gets no model: the plugin sets it on build and plan", "opencode", "openai/good:high", []string{"run", "ok"}, []string{"run", "ok"}},
		{"opencode, no command", "opencode", "openai/good", nil, nil},
		{"opencode, -m passed reaches it untouched", "opencode", "openai/good", []string{"run", "-m", "x", "ok"}, []string{"run", "-m", "x", "ok"}},
		{"claude's -m is no model flag", "claude", "opus", []string{"-m", "x"}, []string{"--plugin-dir", plugin, "--model", "opus", "-m", "x"}},
	}
	for _, c := range cases {
		if got := harnessArgs(c.harness, root, c.model, c.passed); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// Claims 1, 3 and 4: the first start places .fomo (checking only this harness's models, on stderr alone) with the lock
// free when the harness starts; the second finds a .fomo that meets factory.toml and neither fetches nor swaps it.
func TestRunPlacesOnceChecksOneHarnessAndNeverTouchesStdout(t *testing.T) {
	s := placedProject(t, threeModels)
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	var listed []string
	s.e.lister = func(h string) ([]string, error) { listed = append(listed, h); return []string{"openai/good"}, nil }

	out, errs, code := s.runCmd("pi", "--exe-arg", "pre", "--", "-p", "ok")
	if code != 0 || out != "" || !strings.Contains(errs, "placed 2 skills and 2 agents in ") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	if !slices.Equal(listed, []string{"pi"}) {
		t.Errorf("models asked of %v, want pi alone", listed)
	}
	if len(st.calls) != 1 || !st.calls[0].lockFree || st.calls[0].program != filepath.Join("/bin", "pi") ||
		!slices.Equal(st.calls[0].args, []string{"pre", "--model", "openai/good:high", "-p", "ok"}) {
		t.Errorf("starts: %+v", st.calls)
	}

	// The release is unreachable and the project's tag is gone: a placed .fomo that meets the requirement is not resolved.
	before := s.fomoFile(t, "placed.json")
	os.RemoveAll(s.repo)
	s.e.cache = t.TempDir()
	listed = nil
	out, errs, code = s.runCmd("claude", "--cache", s.e.cache)
	if code != 0 || out != "" || errs != "" || len(listed) != 0 || len(st.calls) != 2 || s.fomoFile(t, "placed.json") != before {
		t.Errorf("second start: exit %d, stdout %q, stderr %q, listed %v, starts %d", code, out, errs, listed, len(st.calls))
	}
	if got := st.calls[1].args; len(got) < 2 || got[0] != "--plugin-dir" || !samePath(got[1], s.fomo()) {
		t.Errorf("claude was started with %q", got)
	}
}

// samePath reports whether a and b name the same existing file: on Windows a temporary folder can be named in its short
// (8.3) form by the test and in its long form by git, so the strings differ.
func samePath(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// Claims 4 and 5: the harness's own status comes back; nothing starts when .fomo cannot be placed, when the harness is
// not on the PATH, or when it cannot be started; and none of these writes to stdout.
func TestRunExitCodesAndWhatStopsAStart(t *testing.T) {
	s := placedProject(t, threeModels)
	st := &starts{code: 9}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if out, _, code := s.runCmd("claude"); code != 9 || out != "" {
		t.Errorf("harness status: exit %d, stdout %q; want 9 and nothing", code, out)
	}

	st.calls, st.failWith = nil, errors.New("exec format error")
	if out, errs, code := s.runCmd("claude"); code != exitFailed || out != "" || !strings.Contains(errs, "cannot start") {
		t.Errorf("a start that fails: exit %d, stdout %q, stderr %q", code, out, errs)
	}

	st.calls, st.failWith, st.missing = nil, nil, map[string]bool{"opencode": true}
	if out, errs, code := s.runCmd("opencode"); code != exitFailed || out != "" || len(st.calls) != 0 || !strings.Contains(errs, "--exe") {
		t.Errorf("no harness on the PATH: exit %d, stdout %q, stderr %q, starts %d", code, out, errs, len(st.calls))
	}

	// A damaged .fomo and a repository that is gone: no whole .fomo to keep, so nothing starts.
	os.WriteFile(s.fomo("skills", "s-map", "SKILL.md"), []byte("damaged"), 0o644)
	os.RemoveAll(s.repo)
	s.e.cache = t.TempDir()
	st.calls = nil
	if out, _, code := s.runCmd("claude", "--cache", s.e.cache); code != exitFailed || out != "" || len(st.calls) != 0 {
		t.Errorf("nothing to place from: exit %d, stdout %q, starts %d; want 3 and none", code, out, len(st.calls))
	}
}

// The harness is named, and what is not a flag of run is a usage error: exit 2, stderr only.
func TestRunUsageErrors(t *testing.T) {
	s := placedProject(t, threeModels)
	for _, args := range [][]string{{}, {"vim"}, {"claude", "stray"}, {"claude", "--nope"}} {
		if out, _, code := s.runCmd(args...); code != exitUsage || out != "" {
			t.Errorf("run %v: exit %d, stdout %q; want 2 and nothing", args, code, out)
		}
	}
}

// Claim 8, as far as a Linux run can show it: the shim rules (Windows only) on files this test builds. The real
// Windows start of a shim is in run_windows_test.go.
func TestRunStartsWhatAnNpmShimNamesAndRefusesOtherScripts(t *testing.T) {
	s := placedProject(t, threeModels)
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	s.e.launch.windows = true
	bin := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(bin, name)
		os.WriteFile(p, []byte(text), 0o755)
		return p
	}
	write("node.exe", "")
	write("tool.exe", "")
	script := write("cli.js", "")
	s.e.launch.lookPath = func(name string) (string, error) {
		switch name {
		case "claude", "pi", "opencode":
			return write(name+".cmd", map[string]string{
				"claude":   "@ECHO off\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%dp0%\\tool.exe\"   %*\r\n",
				"pi":       "@ECHO off\r\nIF EXIST \"%dp0%\\node.exe\" (\r\n  SET \"_prog=%dp0%\\node.exe\"\r\n)\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\cli.js\" %*\r\n",
				"opencode": "@echo off\r\necho not an npm shim\r\n",
			}[name]), nil
		}
		if name == "my.cmd" {
			return name, nil
		}
		return "", errors.New("no")
	}
	if _, errs, code := s.runCmd("claude", "--", "a\nb"); code != 0 || st.calls[0].program != filepath.Join(bin, "tool.exe") || st.calls[0].args[len(st.calls[0].args)-1] != "a\nb" {
		t.Errorf("claude shim: exit %d, %+v\n%s", code, st.calls, errs)
	}
	if _, errs, code := s.runCmd("pi", "--exe-arg", "x"); code != 0 || st.calls[1].program != filepath.Join(bin, "node.exe") || !slices.Equal(st.calls[1].args[:2], []string{script, "x"}) {
		t.Errorf("pi shim: exit %d, %+v\n%s", code, st.calls, errs)
	}
	if out, errs, code := s.runCmd("opencode"); code != exitFailed || out != "" || len(st.calls) != 2 || !strings.Contains(errs, "--exe") {
		t.Errorf("a .cmd that is no shim: exit %d, starts %d\n%s", code, len(st.calls), errs)
	}
	// --exe is used as given, and its --exe-arg values come before run's own arguments.
	if _, _, code := s.runCmd("opencode", "--exe", "my.cmd", "--exe-arg", "e1", "--exe-arg", "e2", "--", "run"); code != 0 || len(st.calls) != 3 ||
		!slices.Equal(st.calls[2].args[:3], []string{"e1", "e2", "run"}) {
		t.Errorf("--exe: exit %d, %+v", code, st.calls)
	}
}

func (s setup) writeFactory(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.project, "factory.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A .fomo placed by fomo-agents 0.3.0 (marketplace.json, a record without a layout or a config) is whole by its hashes
// but is not a plugin folder: run places it again, and the next start leaves it.
func TestRunPlacesAnOldLayoutAgain(t *testing.T) {
	s := placedProject(t, threeModels)
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if _, errs, code := s.run("install"); code != 0 {
		t.Fatalf("install: %d %s", code, errs)
	}
	market := []byte(`{"name":"fomo"}`)
	os.Remove(s.fomo(".claude-plugin", "plugin.json"))
	os.WriteFile(s.fomo(".claude-plugin", "marketplace.json"), market, 0o644)
	var rec map[string]any
	json.Unmarshal([]byte(s.fomoFile(t, "placed.json")), &rec)
	files := rec["files"].(map[string]any)
	delete(files, ".claude-plugin/plugin.json")
	files[".claude-plugin/marketplace.json"] = fmt.Sprintf("%x", sha256.Sum256(market))
	delete(rec, "layout")
	delete(rec, "config")
	data, _ := json.Marshal(rec)
	os.WriteFile(s.fomo("placed.json"), data, 0o644)
	if _, whole := agentproject.Current(s.project, false); !whole {
		t.Fatal("the 0.3.0-style tree should be whole by its hashes")
	}

	if _, errs, code := s.runCmd("claude"); code != 0 || !strings.Contains(errs, "placed 2 skills") {
		t.Fatalf("exit %d, stderr %q: the old layout was not placed again", code, errs)
	}
	if !pathExists(s.fomo(".claude-plugin", "plugin.json")) || pathExists(s.fomo(".claude-plugin", "marketplace.json")) || len(st.calls) != 1 {
		t.Error("after run: plugin.json is missing, marketplace.json is still there, or the harness did not start")
	}
	if _, errs, code := s.runCmd("claude"); code != 0 || errs != "" {
		t.Errorf("second start: exit %d, stderr %q; the new layout should be left alone", code, errs)
	}
}

// Edits to [agents] (here an agent's model) reach the next run without an install; an unchanged table places nothing.
func TestRunPlacesAgainWhenTheAgentsTableChanged(t *testing.T) {
	const models = "[agents]\npackage = \"1.0.0\"\n[agents.claude.models]\nx-reader = \"%s\"\n"
	s := placedProject(t, fmt.Sprintf(models, "opus"))
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if _, errs, code := s.runCmd("claude"); code != 0 || !strings.Contains(s.fomoFile(t, "agents", "x-reader.md"), "opus") {
		t.Fatalf("first start: exit %d, %s", code, errs)
	}
	if _, errs, _ := s.runCmd("claude"); errs != "" {
		t.Errorf("an unchanged table placed again: %q", errs)
	}
	s.writeFactory(t, fmt.Sprintf(models, "sonnet"))
	if _, errs, code := s.runCmd("claude"); code != 0 || !strings.Contains(s.fomoFile(t, "agents", "x-reader.md"), "sonnet") {
		t.Errorf("the edited model did not reach .fomo: exit %d, %s", code, errs)
	}
}

// Two runs in one checkout: the one that gets the lock second finds a .fomo that meets factory.toml by then, and does
// not place (here the package repository is gone, so a second placing would fail).
func TestRunDoesNotPlaceAgainWhenAnotherRunDidWhileItWaitedForTheLock(t *testing.T) {
	s := placedProject(t, "[agents]\npackage = \"^1.0.0\"\n")
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	s.e.beforeLock = func() {
		e := s.e
		e.beforeLock = nil
		s.e = e
		if _, errs, code := s.run("install"); code != 0 {
			t.Errorf("the other run: %d %s", code, errs)
		}
		os.RemoveAll(s.repo)
	}
	if _, errs, code := s.runCmd("claude"); code != 0 || errs != "" || len(st.calls) != 1 {
		t.Errorf("exit %d, stderr %q, starts %d; want a start with no placing", code, errs, len(st.calls))
	}
}

// parseShim reads the forms npm and pnpm write and no script as a program.
func TestParseShimForms(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"tool.exe", "cli.js"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o755)
	}
	lookNode := func(string) (string, error) { return "/usr/bin/node", nil }
	node, tool, js := "/usr/bin/node", filepath.Join(dir, "tool.exe"), filepath.Join(dir, "cli.js")
	cases := []struct {
		name, text, program string
		before              []string
		ok                  bool
	}{
		{"npm 7 exe", "@ECHO off\r\n\"%dp0%\\tool.exe\"   %*\r\n", tool, nil, true},
		{"npm 7 node script", "IF EXIST \"%dp0%\\node.exe\" (\r\n)\r\nendLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\"  \"%dp0%\\cli.js\" %*\r\n", node, []string{js}, true},
		{"npm 6", "@IF EXIST \"%~dp0\\node.exe\" (\r\n  \"%~dp0\\node.exe\"  \"%~dp0\\cli.js\" %*\r\n) ELSE (\r\n  SETLOCAL\r\n  SET PATHEXT=%PATHEXT:;.JS;=;%\r\n  node  \"%~dp0\\cli.js\" %*\r\n)", node, []string{js}, true},
		{"pnpm", "@SETLOCAL\r\n@IF EXIST \"%~dp0\\node.exe\" (\r\n  @SET \"_prog=%~dp0\\node.exe\"\r\n) ELSE (\r\n  @SET \"_prog=node\"\r\n)\r\n@endLocal & @goto #_undefined_# 2>NUL || title %COMSPEC% & \"%_prog%\" \"%~dp0\\cli.js\" %*\r\n", node, []string{js}, true},
		{"a script as the program", "\"%dp0%\\cli.js\" %*\r\n", "", nil, false},
		{"no arguments passed on", "@echo off\r\necho hi\r\n", "", nil, false},
		{"the program is not there", "\"%dp0%\\gone.exe\" %*\r\n", "", nil, false},
		{"the script is not there", "node \"%dp0%\\gone.js\" %*\r\n", "", nil, false},
	}
	for _, c := range cases {
		program, before, ok := parseShim(c.text, dir, lookNode)
		if ok != c.ok || (ok && (program != c.program || !slices.Equal(before, c.before))) {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.name, program, before, ok, c.program, c.before, c.ok)
		}
	}
}

// FOMO-69's keep rule: when the release cannot be fetched, a whole tree of a release in range is kept and started even
// if it is stale (rendered from other [agents] choices), with a warning saying why. One that is out of range exits 3.
func TestRunKeepsAStaleWholeTreeWhenTheReleaseCannotBeFetched(t *testing.T) {
	const models = "[agents]\npackage = \"^1.0.0\"\n[agents.claude.models]\nx-reader = \"%s\"\n"
	s := placedProject(t, fmt.Sprintf(models, "opus"))
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if _, errs, code := s.runCmd("claude"); code != 0 {
		t.Fatalf("first start: %d %s", code, errs)
	}
	s.writeFactory(t, fmt.Sprintf(models, "sonnet"))
	os.RemoveAll(s.repo)
	out, errs, code := s.runCmd("claude")
	if code != 0 || out != "" || len(st.calls) != 2 || !strings.Contains(errs, "warning: .fomo was rendered from other [agents] choices than factory.toml holds; run install when the release can be fetched") ||
		!strings.Contains(s.fomoFile(t, "agents", "x-reader.md"), "opus") {
		t.Errorf("exit %d, starts %d, stderr %q", code, len(st.calls), errs)
	}
	s.writeFactory(t, "[agents]\npackage = \"^2.0.0\"\n")
	if _, _, code := s.runCmd("claude"); code != exitFailed || len(st.calls) != 2 {
		t.Errorf("a tree out of range: exit %d, starts %d; want 3 and no start", code, len(st.calls))
	}
}

// A tree placed at layout 1 (agents.json without primary_model) is placed again by the next run.
func TestRunPlacesLayoutOneAgain(t *testing.T) {
	s := placedProject(t, threeModels)
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if _, errs, code := s.run("install"); code != 0 {
		t.Fatalf("install: %d %s", code, errs)
	}
	var rec map[string]any
	json.Unmarshal([]byte(s.fomoFile(t, "placed.json")), &rec)
	rec["layout"] = 1
	data, _ := json.Marshal(rec)
	os.WriteFile(s.fomo("placed.json"), data, 0o644)
	if _, errs, code := s.runCmd("claude"); code != 0 || !strings.Contains(errs, "placed 2 skills") {
		t.Fatalf("exit %d, stderr %q: layout 1 was not placed again", code, errs)
	}
}

// FOMO-90: where PI has only its ChatGPT login (openai-codex), run pi places the PI agents and starts PI on
// openai-codex/<id>, listing PI once; with an openai login both keep openai/<id>.
func TestRunPIUsesTheProviderOfPIsOpenAILogin(t *testing.T) {
	const cfg = threeModels + "[agents.pi.models]\nx-reader = \"openai/small\"\n"
	for _, c := range []struct {
		name, provider string
		listing        []string
	}{
		{"ChatGPT login only", "openai-codex", []string{"openai-codex/good", "good", "openai-codex/small", "small"}},
		{"an openai login", "openai", []string{"openai/good", "good", "openai/small", "small", "openai-codex/good", "openai-codex/small"}},
	} {
		s := placedProject(t, cfg)
		st := &starts{}
		s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
		listed := 0
		s.e.lister = func(h string) ([]string, error) { listed++; return c.listing, nil }
		_, errs, code := s.runCmd("pi", "--", "-p", "ok")
		if code != 0 || strings.Contains(errs, "warning") || listed != 1 {
			t.Fatalf("%s: exit %d, listed %d, stderr %q", c.name, code, listed, errs)
		}
		if want := []string{"--model", c.provider + "/good:high", "-p", "ok"}; len(st.calls) != 1 || !slices.Equal(st.calls[0].args, want) {
			t.Errorf("%s: starts %+v, want %q", c.name, st.calls, want)
		}
		if got := s.fomoFile(t, "pi", "agents", "x-reader.md"); !strings.Contains(got, `model: "`+c.provider+`/small"`) {
			t.Errorf("%s: pi reader:\n%s", c.name, got)
		}
		// A placed .fomo that meets factory.toml: PI is listed for the orchestrator model alone; a passed model is not.
		listed, st.calls = 0, nil
		s.runCmd("pi")
		s.runCmd("pi", "--", "--model", "x")
		if listed != 1 || len(st.calls) != 2 || !slices.Equal(st.calls[0].args, []string{"--model", c.provider + "/good:high"}) || !slices.Equal(st.calls[1].args, []string{"--model", "x"}) {
			t.Errorf("%s: second runs listed %d, starts %+v", c.name, listed, st.calls)
		}
	}
}
