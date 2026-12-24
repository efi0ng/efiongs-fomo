package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const accountFile = `
[agents.opencode]
model = "openai/gpt-6:high"

[account.session_before]
linux = "echo before $HOME"
windows = "echo win"

[account.setup]
linux = "echo setup"
`

// A launcher that cannot read TOML asks for the model and the hooks: the model as written, the hook of this operating
// system, an empty line where the file has none, and an unknown key of [account] is named.
func TestModelAndHookAnswers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "factory.toml")
	if err := os.WriteFile(file, []byte(accountFile), 0o644); err != nil {
		t.Fatal(err)
	}
	ask := func(file string, args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		e := env{cwd: dir}
		return run(append(args, "--config", file), &out, &errs, e), out.String(), errs.String()
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"model", "opencode"}, "openai/gpt-6:high\n"},
		{[]string{"model", "claude"}, "\n"},
		{[]string{"hook", "session_before"}, "echo before $HOME\n"},
		{[]string{"hook", "session_after"}, "\n"},
	} {
		if code, out, errs := ask(file, c.args...); code != 0 || out != c.want {
			t.Errorf("%v: exit %d, out %q (want %q), err %q", c.args, code, out, c.want, errs)
		}
	}
	if code, out, errs := ask(file, "model", "pi"); code != exitUsage || out != "" || !strings.Contains(errs, "claude, opencode") {
		t.Errorf("model pi: exit %d, out %q, err %q; want 2 naming claude and opencode", code, out, errs)
	}
	if code, out, errs := ask(file, "hook", "setup"); code != 0 || out != "echo setup\n" || errs != "" {
		t.Errorf("hook setup: exit %d, out %q, err %q", code, out, errs)
	}
	if code, _, errs := ask(file, "hook", "nothing"); code != exitUsage || !strings.Contains(errs, "session_before") {
		t.Errorf("hook nothing: exit %d, err %q", code, errs)
	}
	other := filepath.Join(dir, "other.toml")
	os.WriteFile(other, []byte("[account.session_before]\nwindows = \"echo win\"\n"), 0o644)
	if code, out, errs := ask(other, "hook", "session_before"); code != 0 || out != "\n" || errs != "fomo-agents: warning: the session_before hook is declared for windows only, so it does not run on linux\n" {
		t.Errorf("a hook for the other system only: exit %d, out %q, err %q", code, out, errs)
	}
	if code, _, errs := ask(other, "hook", "session_after"); code != 0 || errs != "" {
		t.Errorf("a hook declared nowhere is silent: exit %d, err %q", code, errs)
	}
	bad := filepath.Join(dir, "bad.toml")
	os.WriteFile(bad, []byte("[account.session_before]\nlinux = \"x\"\nmac = \"y\"\n"), 0o644)
	if code, _, errs := ask(bad, "hook", "session_before"); code != exitFailed || !strings.Contains(errs, "account.session_before.mac") {
		t.Errorf("unknown key: exit %d, err %q", code, errs)
	}
}
