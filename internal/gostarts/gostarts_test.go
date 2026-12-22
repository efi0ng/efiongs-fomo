package gostarts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const starter = "fixture/command"

// module writes a fixture module in a temp folder. Its go.mod requires golang.org/x/sys, taken from the module cache
// through this repository's go.sum, so the fixtures load with no network.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	sum, err := os.ReadFile(filepath.Join("..", "..", "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	files["go.mod"] = "module fixture\n\ngo 1.27.5\n\nrequire golang.org/x/sys v0.50.0\n"
	files["go.sum"] = string(sum)
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func names(found []Finding) []string {
	var out []string
	for _, f := range found {
		out = append(out, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Code))
	}
	return out
}

// Claim: every refused form is named at its file and line, by the object it resolves to (an alias, a dot import and a
// function value included), in a file built for one system only, and a `|=` of the other flags is left alone.
func TestRefusesEveryForm(t *testing.T) {
	root := module(t, map[string]string{
		"calls.go": `package p

import (
	"os"
	osexec "os/exec"
	"syscall"
)

func calls() {
	osexec.Command("a")
	_ = osexec.CommandContext
	_, _ = os.StartProcess("a", nil, nil)
	_, _, _ = syscall.StartProcess("a", nil, nil)
}
`,
		"dot.go": `package p

import . "os/exec"

func dot() { Command("a") }
`,
		"values.go": `package p

import "os/exec"

type holder struct{ cmd exec.Cmd }

func values(ok *exec.Cmd) (*exec.Cmd, error) {
	_ = exec.Cmd{}
	_ = new(exec.Cmd)
	var c exec.Cmd
	c.SysProcAttr = nil
	ok.SysProcAttr = nil
	return ok, nil
}
`,
		"other_linux.go": `package p

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func other() {
	_ = unix.Exec("a", nil, nil)
	_ = syscall.Exec("a", nil, nil)
	_, _ = syscall.ForkExec("a", nil, nil)
}
`,
		"winonly_windows.go": `package p

import (
	"syscall"

	"golang.org/x/sys/windows"
)

const detached = 0x8

func winonly(a *syscall.SysProcAttr, flags uint32) {
	a.CreationFlags = windows.CREATE_NO_WINDOW
	a.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	a.CreationFlags |= detached
	a.CreationFlags |= 0x200 | 0x8
	a.CreationFlags |= flags | windows.DETACHED_PROCESS
	_ = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	_ = windows.CreateProcess
	_ = windows.ShellExecute
}
`,
		"forms.go": `package p

import "os/exec"

func forms(c *exec.Cmd) {
	(c.SysProcAttr) = nil
	_ = (new)(exec.Cmd)
	_ = new((exec.Cmd))
}
`,
		"line.go": `package p

import "os/exec"

//line elsewhere.go:100
var _ = exec.Command
`,
		"forms_windows.go": `package p

import (
	"syscall"

	"golang.org/x/sys/windows"
)

func forms2(a *syscall.SysProcAttr) {
	(a.CreationFlags) = 0x200
	a.CreationFlags |= windows.CREATE_NEW_CONSOLE
	_ = syscall.SysProcAttr{false, "", 0x8, 0, nil, nil, false, nil, 0}
	_ = syscall.CreateProcessAsUser
	_ = windows.CreateProcessAsUser
}
`,
	})
	found, err := Check(root, starter, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"calls.go:10 exec.Command",
		"calls.go:11 exec.CommandContext",
		"calls.go:12 os.StartProcess",
		"calls.go:13 syscall.StartProcess",
		"dot.go:5 exec.Command",
		"forms.go:6 exec.Cmd.SysProcAttr=",
		"forms.go:7 exec.Cmd",
		"forms.go:8 exec.Cmd",
		"forms_windows.go:10 syscall.SysProcAttr.CreationFlags=",
		"forms_windows.go:11 CREATE_NEW_CONSOLE",
		"forms_windows.go:12 DETACHED_PROCESS",
		"forms_windows.go:13 syscall.CreateProcessAsUser",
		"forms_windows.go:14 windows.CreateProcessAsUser",
		"line.go:6 exec.Command",
		"other_linux.go:10 unix.Exec",
		"other_linux.go:11 syscall.Exec",
		"other_linux.go:12 syscall.ForkExec",
		"values.go:5 exec.Cmd",
		"values.go:8 exec.Cmd",
		"values.go:9 exec.Cmd",
		"values.go:10 exec.Cmd",
		"values.go:11 exec.Cmd.SysProcAttr=",
		"values.go:12 exec.Cmd.SysProcAttr=",
		"winonly_windows.go:12 syscall.SysProcAttr.CreationFlags=",
		"winonly_windows.go:14 DETACHED_PROCESS",
		"winonly_windows.go:15 DETACHED_PROCESS",
		"winonly_windows.go:16 DETACHED_PROCESS",
		"winonly_windows.go:17 DETACHED_PROCESS",
		"winonly_windows.go:18 windows.CreateProcess",
		"winonly_windows.go:19 windows.ShellExecute",
	}
	if got := names(found); !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// Claim: an exemption covers its own file and form only; the starter's package is left out whole.
func TestAnExemptionCoversOnlyItsFileAndForm(t *testing.T) {
	root := module(t, map[string]string{
		"command/command.go": "package command\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
		"a.go":               "package p\n\nimport \"os/exec\"\n\nvar _ = exec.Command\nvar _ = exec.CommandContext\n",
		"b.go":               "package p\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
	})
	allow, err := ParseAllow("a.go:exec.Command")
	if err != nil {
		t.Fatal(err)
	}
	found, err := Check(root, starter, []Allow{allow})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.go:6 exec.CommandContext", "b.go:5 exec.Command"}
	if got := names(found); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, bad := range []string{"a.go: ", ":exec.Command", " :exec.Command", "a.go", "a.go:"} {
		if _, err := ParseAllow(bad); err == nil {
			t.Errorf("ParseAllow(%q) accepted a form with no file or no form", bad)
		}
	}
}

// Claim: code that starts nothing is clean: a *exec.Cmd parameter, field or result, and `|=` of other flags.
func TestCleanCodeHasNoFindings(t *testing.T) {
	root := module(t, map[string]string{
		"clean.go":         "package p\n\nimport \"os/exec\"\n\ntype runner struct{ cmd *exec.Cmd }\n\nfunc run(c *exec.Cmd) (*exec.Cmd, error) { return c, c.Run() }\n",
		"clean_windows.go": "package p\n\nimport \"syscall\"\n\nfunc add(c *runner) { c.cmd.SysProcAttr.CreationFlags |= 0x200 }\n\nvar _ syscall.SysProcAttr\n",
	})
	found, err := Check(root, starter, nil)
	if err != nil || len(found) != 0 {
		t.Errorf("got %q, %v; want nothing", names(found), err)
	}
}

// Claim: a package that does not type-check for one system only, or a root with no package, is an error, never a
// clean result.
func TestAPackageThatDoesNotLoadIsAnError(t *testing.T) {
	root := module(t, map[string]string{
		"ok.go":            "package p\n",
		"broken_darwin.go": "package p\n\nvar _ = undefinedName\n",
	})
	if found, err := Check(root, starter, nil); err == nil {
		t.Errorf("a package broken on darwin passed: %q", names(found))
	}
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "go.mod"), []byte("module fixture\n\ngo 1.27.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(empty, starter, nil); !errors.Is(err, ErrNoPackages) {
		t.Errorf("got %v, want ErrNoPackages", err)
	}
}

// Claim: a system with no package to load does not hide what another system found.
func TestASystemWithNoPackageDoesNotHideTheOthers(t *testing.T) {
	root := module(t, map[string]string{
		"only_windows.go": "package p\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
	})
	found, err := Check(root, starter, nil)
	if want := []string{"only_windows.go:5 exec.Command"}; err != nil || !slices.Equal(names(found), want) {
		t.Errorf("got %q, %v; want %q", names(found), err, want)
	}
}
