package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func runMain(args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := run(args, &out, &errs)
	return code, out.String(), errs.String()
}

const clean = "package p\n\nfunc f() {}\n"
const dirty = "package p\n\nimport \"os/exec\"\n\nfunc f() { _ = exec.Command(\"a\") }\n"

// Claims: 0 clean, 1 findings, 2 could not run (no package, bad --allow, no --starter, a package that does not
// type-check), each with and without --json; a finding's file is relative to the root with forward slashes; no
// finding prints an empty list, not null.
func TestExitCodesAndJSON(t *testing.T) {
	good := module(t, map[string]string{"a/clean.go": clean})
	bad := module(t, map[string]string{"sub/dir/start.go": dirty})
	broken := module(t, map[string]string{"b.go": "package p\n\nfunc f() { undefined() }\n"})
	for _, c := range []struct {
		name string
		args []string
		want int
	}{
		{"clean", []string{"check", "--root", good, "--starter", starter}, 0},
		{"finding", []string{"check", "--root", bad, "--starter", starter}, 1},
		{"allowed", []string{"check", "--root", bad, "--starter", starter, "--allow", "sub/dir/start.go:exec.Command"}, 0},
		{"no package", []string{"check", "--root", t.TempDir(), "--starter", starter}, 2},
		{"malformed allow", []string{"check", "--root", good, "--starter", starter, "--allow", "nocolon"}, 2},
		{"no starter", []string{"check", "--root", good}, 2},
		{"no root", []string{"check", "--starter", starter}, 2},
		{"does not type-check", []string{"check", "--root", broken, "--starter", starter}, 2},
		{"no command", nil, 2},
	} {
		for _, asJSON := range []bool{false, true} {
			args := c.args
			if asJSON {
				args = append(append([]string{}, args...), "--json")
			}
			if code, out, errs := runMain(args...); code != c.want {
				t.Errorf("%s json=%v: exit %d, want %d (out %q, err %q)", c.name, asJSON, code, c.want, out, errs)
			} else if c.want == 2 && out != "" {
				t.Errorf("%s json=%v: stdout %q on exit 2", c.name, asJSON, out)
			}
		}
	}

	code, out, _ := runMain("check", "--root", bad, "--starter", starter, "--json")
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || code != 1 || len(list) == 0 {
		t.Fatalf("findings: %d %v %q", code, err, out)
	}
	if list[0]["file"] != "sub/dir/start.go" || list[0]["line"] != float64(5) || list[0]["code"] != "exec.Command" || list[0]["message"] == "" {
		t.Errorf("finding: %v", list[0])
	}
	if _, out, _ := runMain("check", "--root", good, "--starter", starter, "--json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("clean json: %q, want []", out)
	}
	if _, out, _ := runMain("check", "--root", bad, "--starter", starter); !strings.HasPrefix(out, "sub/dir/start.go:5: exec.Command: ") {
		t.Errorf("text: %q", out)
	}
}

func TestVersionEndsWithTheSuiteVersion(t *testing.T) {
	if code, out, _ := runMain("--version"); code != 0 || !strings.HasPrefix(out, "go-starts v"+Version+" (efiongs-fomo ") ||
		!strings.HasSuffix(out, ")\n") {
		t.Errorf("version: %d %q", code, out)
	}
}
