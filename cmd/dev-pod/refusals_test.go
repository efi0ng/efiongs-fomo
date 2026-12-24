package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

const projectText = `
work_user = "agent"
wait_minutes = 10
idle_minutes = 30
repos = ["/home/agent/project"]
idle_ignore = ["bash"]
setup_seconds = 600
update_seconds = 300
[commands]
setup = "true"
`

const forbidden = "write-secret-9f3"

// `up` refuses before it makes any call to the pool or reads a key: a plan that is no slug, a quick fix without a key or
// words, a missing machine file the project needs, and a secret
// the never-send list forbids, by name and by value. The pool's address is a listener that counts its callers; the refusals
// name files and keys and hold no value.
func TestUpRefusesBeforeAnyPoolCall(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"AppData", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(v, dir)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var calls atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			calls.Add(1)
			conn.Close()
		}
	}()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	machine := write("machine.toml", "ssh_key_file = '"+filepath.Join(dir, "key")+"'\npool_ssh_key_file = '"+filepath.Join(dir, "poolkey")+"'\n[pool]\nurl = 'nats://"+listener.Addr().String()+"'\ncredentials_file = 'a'\nmonitor_credentials_file = 'b'\n")
	write("write.env", "STORE_WRITE_KEY="+forbidden+"\n")
	write("copy.env", "COPIED="+forbidden+"\n")
	byName := write("byname.toml", projectText+"[never_send]\nfiles = ['write.env']\n[[secret_files]]\npath = '"+filepath.Join(dir, "write.env")+"'\nfile = '/home/agent/s.env'\n")
	byValue := write("byvalue.toml", projectText+"[never_send]\nequal_to = [{path = '"+filepath.Join(dir, "write.env")+"', key = 'STORE_WRITE_KEY'}]\n[[secret_files]]\npath = '"+filepath.Join(dir, "copy.env")+"'\nkeys = ['COPIED']\nfile = '/home/agent/s.env'\n")
	emptyTools := filepath.Join(dir, "empty-tools")
	if err := os.Mkdir(emptyTools, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no machine file":        {[]string{"up", "--config", byName, "--plan", "p", "--harness", "claude"}, "machine file"},
		"by name":                {[]string{"up", "--config", byName, "--machine", machine, "--plan", "p", "--harness", "claude"}, "never-send"},
		"by value":               {[]string{"up", "--config", byValue, "--machine", machine, "--plan", "p", "--harness", "claude"}, "never goes to a pod"},
		"a plan that is no slug": {[]string{"up", "--config", byName, "--machine", machine, "--plan", "Bad Plan", "--harness", "claude"}, "must be a slug"},
		"a key that is no key":   {[]string{"up", "--config", byName, "--machine", machine, "--quick-fix", "ABC123", "--words", "w", "--harness", "claude"}, "issue key"},
		"a fix with no words":    {[]string{"up", "--config", byName, "--machine", machine, "--quick-fix", "ABC-1", "--harness", "claude"}, "owner's words"},
		"a missing tools folder": {[]string{"up", "--config", byName, "--machine", machine, "--plan", "p", "--harness", "claude", "--pod-tools", filepath.Join(dir, "absent-tools")}, "absent-tools"},
		"a folder with no tool":  {[]string{"up", "--config", byName, "--machine", machine, "--plan", "p", "--harness", "claude", "--pod-tools", emptyTools}, "holds none of the tools"},
	} {
		var out, errs bytes.Buffer
		code := runMain(tc.args, &out, &errs)
		if code == exitDone || (strings.Contains(name, "tool") && code != exitUsage) || !strings.Contains(errs.String(), tc.want) || strings.Contains(out.String()+errs.String(), forbidden) {
			t.Errorf("%s: exit %d, out %q, errors %q", name, code, out.String(), errs.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "key")); err == nil {
		t.Error("a key was made before the refusals")
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("%d connections to the pool", n)
	}
}

// Claim 1: a product root other than "." (and a product that is none) is a usage error that names the reason, and it comes
// before any file is read or any machine is asked: the command has no settings to read here, so a later step would name them.
func TestATargetSessionRefusesARootOtherThanTheRepositoryRootFirst(t *testing.T) {
	for product, want := range map[string]string{"repo:sub": "roots other than \".\" wait for monorepo support", "re po": "is not repo or repo:root"} {
		var out, errs bytes.Buffer
		code := runMain([]string{"target", "session", "--target", "acct", "--harness", "claude", "--plan", "p1", "--product", product, "--config", filepath.Join(t.TempDir(), "absent.toml")}, &out, &errs)
		if code != exitUsage || !strings.Contains(errs.String(), want) || strings.Contains(errs.String(), "absent.toml") {
			t.Errorf("%q: exit %d, %q", product, code, errs.String())
		}
	}
}

// A --pod-tools folder is enough for `target setup` when it holds any program the install layer places, not only pod-login; one
// with none is refused before any machine is asked.
func TestTargetSetupAcceptsAToolsFolderHoldingAnyToolItPlaces(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent.toml")
	for _, file := range append([]string{""}, target.ToolFiles()...) {
		tools := t.TempDir()
		if file != "" {
			if err := os.WriteFile(filepath.Join(tools, file), []byte("x"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		var out, errs bytes.Buffer
		code := runMain([]string{"target", "setup", "--target", "acct", "--pod-tools", tools, "--config", absent}, &out, &errs)
		if refused := strings.Contains(errs.String(), "holds none of the tools"); refused != (file == "") || (file == "" && code != exitUsage) {
			t.Errorf("tools folder holding %q: exit %d, %q", file, code, errs.String())
		}
	}
}

// A harness that was removed is refused by the target commands (`up` is refused by devpod.Bring, tested there), naming the ones that remain, before any file is read.
func TestHarnessPIIsRefusedNamingClaudeAndOpenCode(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project.toml")
	if err := os.WriteFile(project, []byte(projectText), 0o600); err != nil {
		t.Fatal(err)
	}
	machine := filepath.Join(dir, "absent-machine.toml")
	for name, args := range map[string][]string{
		"target login":   {"target", "login", "--config", project, "--machine", machine, "--target", "acct", "--harness", "pi"},
		"target session": {"target", "session", "--config", project, "--machine", machine, "--target", "acct", "--harness", "pi", "--plan", "p"},
	} {
		var out, errs bytes.Buffer
		code := runMain(args, &out, &errs)
		if code != exitUsage || !strings.Contains(errs.String(), "claude, opencode") {
			t.Errorf("%s: exit %d, errors %q", name, code, errs.String())
		}
	}
}
