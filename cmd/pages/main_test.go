package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

func runIn(dir string, args ...string) (code int, out, errs string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e, dir)
	return code, o.String(), e.String()
}

func TestExitCodesLinesAndTheOptionAfterTheFile(t *testing.T) {
	gitfixture.Isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir()) // the tool prints resolved paths
	if err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(root, "pages.git")
	gitfixture.Git(t, root, "init", "--bare", "-b", "main", bare)
	project := filepath.Join(root, "project")
	gitfixture.Write(t, project, "efiongs-fomo-pages.toml", "team = \"TST\"\nrepository = '"+filepath.ToSlash(bare)+"'\nbase = \"https://pages.example/\"\n")
	gitfixture.Write(t, root, "r.html", "<p>x</p>")
	file := filepath.Join(root, "r.html")

	code, out, _ := runIn(project, "publish", file, "--to", "TST-1/r.html")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); code != 0 || lines[len(lines)-1] != "https://pages.example/TST/TST-1/r.html" {
		t.Errorf("publish FILE --to X: exit %d, %q", code, out)
	}
	if code, out, _ := runIn(project, "list"); code != 0 || out != "https://pages.example/TST/TST-1/r.html\n" {
		t.Errorf("list: exit %d, %q", code, out)
	}
	if code, out, errs := runIn(project, "remove", "TST-1/nope.html"); code != 1 || out != "" || errs != "error: no such page: TST/TST-1/nope.html\n" {
		t.Errorf("remove a missing page: exit %d, %q, %q", code, out, errs)
	}
	if code, _, errs := runIn(project, "publish", file); code != 2 || !strings.Contains(errs, "--to is required") {
		t.Errorf("publish with no --to: exit %d, %q", code, errs)
	}
	if code, _, _ := runIn(project); code != 2 {
		t.Errorf("no command: exit %d", code)
	}
	if code, _, errs := runIn(project, "publish", "./sub//gone.html/", "--to", "TST-1/r.html"); code != 1 || errs != "error: no such file: "+filepath.FromSlash("sub/gone.html")+"\n" {
		t.Errorf("a missing file is named as Python's Path prints it: exit %d, %q", code, errs)
	}
	os.Remove(filepath.Join(project, "efiongs-fomo-pages.toml"))
	if code, _, errs := runIn(project, "list", "BAD/NAME"); code != 3 || !strings.HasPrefix(errs, "not published: no efiongs-fomo-pages.toml") {
		t.Errorf("list with a bad name and no settings: exit %d, %q (settings are read first)", code, errs)
	}
	code, out, errs := runIn(project, "publish", file, "--to", "TST-1/r.html")
	if want := "not published: no efiongs-fomo-pages.toml in " + project + " or above\n" + file + "\n"; code != 3 || out != "" || errs != want {
		t.Errorf("no settings: exit %d, %q, %q, want %q", code, out, errs, want)
	}
}

func TestVersionLineNamesTheSuite(t *testing.T) {
	code, out, _ := runIn(".", "--version")
	if code != 0 || !strings.HasPrefix(out, "pages v"+Version+" (efiongs-fomo ") || !strings.HasSuffix(out, ")\n") {
		t.Errorf("exit %d, %q", code, out)
	}
}
