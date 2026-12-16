package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// check-package reads a package folder and writes nothing: exit 0 and no line for a whole package, `error:` lines and
// exit 1 for a broken one, 2 for a wrong command line, 3 for a folder that is no package.
func TestCheckPackageExitsByWhatItFindsAndWritesNothing(t *testing.T) {
	files := map[string]string{
		"package.json":                        `{"pi":{"skills":["./skills/s"],"extensions":["./skills/efiongs-fomo-linear/pi-extension/deny-paths.ts"],"subagents":{"agents":["./agents"]}}}`,
		"skills/s/SKILL.md":                   "---\nname: s\ndescription: d\n---\n",
		"agents/a.md":                         "---\nname: a\ndescription: d\nmode: subagent\ninheritSkills: true\n---\n",
		"skills/efiongs-fomo-linear/SKILL.md": "---\nname: efiongs-fomo-linear\ndescription: d\n---\n",
		"skills/efiongs-fomo-linear/pi-extension/deny-paths.ts": "export {}\n",
	}
	files["package.json"] = strings.Replace(files["package.json"], `["./skills/s"]`, `["./skills/efiongs-fomo-linear","./skills/s"]`, 1)
	good := writePackage(t, files)
	run1 := func(args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := run(append([]string{"check-package"}, args...), &out, &errs, env{cwd: good})
		return code, out.String(), errs.String()
	}
	if code, out, errs := run1(); code != 0 || out != "" || errs != "" {
		t.Errorf("the whole package, from its own folder: exit %d\n%s%s", code, out, errs)
	}
	files["agents/a.md"] = strings.Replace(files["agents/a.md"], "inheritSkills: true\n", "", 1)
	broken := writePackage(t, files)
	before, _ := os.ReadFile(filepath.Join(broken, "agents/a.md"))
	if code, out, _ := run1(broken); code != 1 || out != "error: agents/a.md: without inheritSkills: true a pi-subagents child sees no skills\n" {
		t.Errorf("a broken package: exit %d\n%s", code, out)
	}
	if after, _ := os.ReadFile(filepath.Join(broken, "agents/a.md")); !bytes.Equal(before, after) {
		t.Error("the check changed the package")
	}
	if code, _, errs := run1(broken, "extra"); code != 2 || !strings.Contains(errs, "wrong arguments") {
		t.Errorf("two folders: exit %d\n%s", code, errs)
	}
	if code, _, errs := run1(t.TempDir()); code != 3 || !strings.Contains(errs, "is no package folder") {
		t.Errorf("an empty folder: exit %d\n%s", code, errs)
	}
}
