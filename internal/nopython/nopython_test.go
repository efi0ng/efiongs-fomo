package nopython

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func TestRepositoryHasNoPython(t *testing.T) {
	root := git(t, ".", "rev-parse", "--show-toplevel")
	found, err := Violations(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range found {
		t.Error(v)
	}
}

func TestGateNamesEachPythonFile(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	files := map[string]string{
		"a.py": "x = 1\n", "sub/b.PYI": "", "c.pyw": "", "n.ipynb": "{}", "pyproject.toml": "", "setup.py": "",
		"requirements-dev.txt": "", "Pipfile": "", "run": "#!/usr/bin/env python3\nprint(1)\n", "tool": "#!/usr/bin/python\n",
		"ok.sh": "#!/bin/sh\necho python\n", "notes.txt": "python\n", "requirements.md": "",
	}
	for name, text := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	git(t, dir, "add", "-A")
	found, err := Violations(dir)
	if err != nil {
		t.Fatal(err)
	}
	flagged := map[string]bool{}
	for _, v := range found {
		name, _, _ := strings.Cut(v, ": ")
		flagged[name] = true
		if !strings.Contains(v, "no Python in this repository") {
			t.Errorf("%q does not name the rule", v)
		}
	}
	for name := range files {
		want := name != "ok.sh" && name != "notes.txt" && name != "requirements.md"
		if flagged[name] != want {
			t.Errorf("%s: flagged %v, want %v", name, flagged[name], want)
		}
	}
}
