package main

import (
	"bytes"
	"errors"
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
		{"opencode run gets the level as a variant", "opencode", "openai/good:high", []string{"run", "ok"}, []string{"run", "--model", "openai/good#high", "ok"}},
		{"opencode, an id with a colon that is no level stays", "opencode", "or/x:free", []string{"run"}, []string{"run", "--model", "or/x:free"}},
		{"opencode, -m passed", "opencode", "openai/good", []string{"run", "-m", "x", "ok"}, []string{"run", "-m", "x", "ok"}},
		{"claude's -m is no model flag", "claude", "opus", []string{"-m", "x"}, []string{"--plugin-dir", plugin, "--model", "opus", "-m", "x"}},
	}
	for _, c := range cases {
		got, note := harnessArgs(c.harness, root, c.model, c.passed)
		if !slices.Equal(got, c.want) || note != "" {
			t.Errorf("%s: got %q (%q), want %q", c.name, got, note, c.want)
		}
	}
	// OpenCode 2's root command refuses --model: with no run or mini command the model is left out and a note says why.
	got, note := harnessArgs("opencode", root, "openai/good", nil)
	if len(got) != 0 || !strings.Contains(note, "run and mini") {
		t.Errorf("opencode with no command: %q, note %q", got, note)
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
	if len(st.calls) != 1 || !st.calls[0].lockFree || st.calls[0].program != "/bin/pi" ||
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
	if got := st.calls[1].args; len(got) < 2 || got[0] != "--plugin-dir" || got[1] != s.fomo() {
		t.Errorf("claude was started with %q", got)
	}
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
