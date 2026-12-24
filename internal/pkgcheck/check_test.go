package pkgcheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentrender"
)

func splitHead(text string) ([]string, bool) { return agentrender.Head(text) }

const agentText = "---\nname: efiongs-fomo-checker\ndescription: Checks things.\nmode: subagent\ninheritSkills: true\npermission:\n  edit: deny\ndisallowedTools: Edit, Write\n---\n\nLoad efiongs-fomo-quality/references/kernel.md first.\n"

const packageJSON = `{"pi":{"skills":["./skills/efiongs-fomo-linear","./skills/efiongs-fomo-quality"],"extensions":["./skills/efiongs-fomo-linear/pi-extension/deny-paths.ts"],"subagents":{"agents":["./agents"]}}}`

var packageFiles = map[string]string{
	"package.json":                                              packageJSON,
	"agents/efiongs-fomo-checker.md":                            agentText,
	"skills/efiongs-fomo-quality/SKILL.md":                      "---\nname: efiongs-fomo-quality\ndescription: Quality.\n---\nRead references/kernel.md and scripts/run.sh.\n",
	"skills/efiongs-fomo-quality/references/kernel.md":          "Kernel.\n",
	"skills/efiongs-fomo-quality/scripts/run.sh":                "echo\n",
	"skills/efiongs-fomo-linear/SKILL.md":                       "---\nname: efiongs-fomo-linear\ndescription: Linear.\n---\n",
	"skills/efiongs-fomo-linear/pi-extension/deny-paths.ts":     "export {}\n",
	"skills/efiongs-fomo-pm/SKILL.md":                           "---\nname: efiongs-fomo-pm\ndescription: PM.\n---\n",
	"skills/efiongs-fomo-quality/references/examples/sample.md": "A sample of another project's text: references/nowhere.md\n",
}

// buildPackage writes the package, with edit applied to its files first (a file set to "" is left out).
func buildPackage(t *testing.T, edit map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{}
	for name, text := range packageFiles {
		files[name] = text
	}
	for name, text := range edit {
		files[name] = text
	}
	for name, text := range files {
		if text == "" {
			continue
		}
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

// The package keeps its `pi` key, its extension and `inheritSkills` until it drops them; a package without them
// (the `fomo` key, no extension, no inheritSkills) passes as well.
func TestAPackageWithoutPIPartsPasses(t *testing.T) {
	fomo := `{"fomo":{"skills":["./skills/efiongs-fomo-linear","./skills/efiongs-fomo-quality"],"agents":["./agents"]}}`
	agent := strings.Replace(agentText, "inheritSkills: true\n", "", 1)
	dir := buildPackage(t, map[string]string{"package.json": fomo, "agents/efiongs-fomo-checker.md": agent})
	if problems, err := Check(dir); err != nil || len(problems) != 0 {
		t.Fatalf("got %q, %v", problems, err)
	}
}

func TestAWellFormedPackagePasses(t *testing.T) {
	if problems, err := Check(buildPackage(t, nil)); err != nil || len(problems) != 0 {
		t.Fatalf("got %q, %v", problems, err)
	}
	if _, err := Check(t.TempDir()); err == nil {
		t.Error("a folder with no package.json was checked")
	}
}

// Each rule of test_headers.py, test_manifests.py and test_package_layout.py refuses its own broken copy, once.
func TestEachRuleRefusesItsBrokenPackage(t *testing.T) {
	for name, c := range map[string]struct {
		edit map[string]string
		want string
	}{
		"a bad YAML value in an agent": {map[string]string{"agents/efiongs-fomo-checker.md": strings.Replace(agentText, "Checks things.", "Checks: things.", 1)}, "agents/efiongs-fomo-checker.md: line 3: plain value holds ': '"},
		"a skill with no name":         {map[string]string{"skills/efiongs-fomo-linear/SKILL.md": "---\ndescription: Linear.\n---\n"}, `skills/efiongs-fomo-linear/SKILL.md: missing "name"`},
		"an unlisted skill":            {map[string]string{"package.json": strings.Replace(packageJSON, `"./skills/efiongs-fomo-linear",`, ``, 1)}, "package.json: lists the skills"},
		"a skill left out of the list": {map[string]string{"skills/efiongs-fomo-other/SKILL.md": "---\nname: efiongs-fomo-other\ndescription: O.\n---\n"}, "package.json: lists the skills"},
		"a listed skill that is gone":  {map[string]string{"package.json": strings.Replace(packageJSON, `"./skills/efiongs-fomo-quality"`, `"./skills/efiongs-fomo-quality","./skills/efiongs-fomo-gone"`, 1)}, "package.json: lists skills/efiongs-fomo-gone, which does not exist"},
		"an agent key outside the set": {map[string]string{"agents/efiongs-fomo-checker.md": strings.Replace(agentText, "mode: subagent\n", "mode: subagent\nmodel: opus\n", 1)}, `keys outside the shared set: ["model"]`},
		"a name that is not the file":  {map[string]string{"agents/efiongs-fomo-checker.md": strings.Replace(agentText, "name: efiongs-fomo-checker", "name: other", 1)}, `name is "other"`},
		"a bash rule":                  {map[string]string{"agents/efiongs-fomo-checker.md": strings.Replace(agentText, "permission:\n", "permission:\n  bash: allow\n", 1)}, "a bash rule is not shared"},
		"an unresolved bundled path":   {map[string]string{"skills/efiongs-fomo-quality/SKILL.md": packageFiles["skills/efiongs-fomo-quality/SKILL.md"] + "See references/missing.md\n"}, "no such bundled file: efiongs-fomo-quality/references/missing.md"},
		"a path in an agent":           {map[string]string{"agents/efiongs-fomo-checker.md": agentText + "Read efiongs-fomo-quality/references/missing.md\n"}, "no such bundled file: efiongs-fomo-quality/references/missing.md"},
		"a bare path in an agent":      {map[string]string{"agents/efiongs-fomo-checker.md": agentText + "Read references/kernel.md\n"}, "a bare references/kernel.md in an agent"},
		"a skill folder named":         {map[string]string{"agents/efiongs-fomo-checker.md": agentText + "Look in the skill's folder or .claude/skills.\n"}, "names a skill folder: skill's folder"},
	} {
		problems, err := Check(buildPackage(t, c.edit))
		if err != nil || !strings.Contains(strings.Join(problems, "\n"), c.want) {
			t.Errorf("%s: got %q, %v; want a line holding %q", name, problems, err, c.want)
		}
	}
	// A problem line is `<file>: <problem>`, as the command prints it after `error: `.
	problems, _ := Check(buildPackage(t, map[string]string{"package.json": strings.Replace(packageJSON, `"./skills/efiongs-fomo-quality"`, `"./skills/efiongs-fomo-quality","./skills/efiongs-fomo-gone"`, 1)}))
	if want := "package.json: lists skills/efiongs-fomo-gone, which does not exist"; !slices.Contains(problems, want) {
		t.Errorf("got %q, want the whole line %q", problems, want)
	}
}

// A bare path after a word character, a slash, a dot, a '<' or a dash belongs to something else, not to the skill.
func TestABarePathFollowingOtherTextIsNotTheSkillsOwn(t *testing.T) {
	dir := buildPackage(t, nil)
	skills := filepath.Join(dir, "skills")
	for text, want := range map[string]int{
		"references/kernel.md":                                    0,
		"see references/missing.md":                               1,
		"x/references/missing.md":                                 0,
		"a-references/missing.md":                                 0,
		"<references/missing.md":                                  0,
		"(references/missing.md)":                                 1,
		"efiongs-fomo-pm/references/a.md":                         1,
		"a/references/efiongs-fomo-quality/references/missing.md": 1,
	} {
		if got := unresolved(text, skills, "efiongs-fomo-quality"); len(got) != want {
			t.Errorf("%q: %q, want %d", text, got, want)
		}
	}
}
