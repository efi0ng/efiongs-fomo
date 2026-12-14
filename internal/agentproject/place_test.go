package agentproject

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
)

const (
	reader = "---\nname: x-reader\ndescription: r\nmode: subagent\ninheritSkills: true\npermission:\n  edit: deny\ndisallowedTools: Edit, Write\n---\nRead.\n"
	writer = "---\nname: x-writer\ndescription: w\nmode: subagent\ninheritSkills: true\npermission:\n  edit: allow\n---\nWrite.\n"
)

// pkgDir writes a package of two skills (and an optional third) and two agents into a fresh folder.
func pkgDir(t *testing.T, marker string) agentpkg.Package {
	t.Helper()
	dir := t.TempDir()
	for p, text := range map[string]string{
		"skills/s-map/SKILL.md":         "map " + marker,
		"skills/s-map/scripts/tools.py": "launcher",
		"skills/s-pm/SKILL.md":          "pm",
		"skills/s-opt/SKILL.md":         "optional",
		"agents/x-reader.md":            reader,
		"agents/x-writer.md":            writer,
	} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return agentpkg.Package{Dir: dir, Ref: "v1.0.0", Commit: "abc" + marker}
}

var layout = agentpkg.Layout{Skills: []string{"./skills/s-map", "./skills/s-pm"}, AgentDirs: []string{"./agents"}}

func request(t *testing.T, cfg string) Request {
	t.Helper()
	c, err := agentconf.Parse(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return Request{Root: t.TempDir(), Package: pkgDir(t, "1"), Layout: layout, Config: c}
}

func read(t *testing.T, r Request, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Root, Dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func place(t *testing.T, r Request) Result {
	t.Helper()
	if err := r.Recover(); err != nil {
		t.Fatal(err)
	}
	res, err := r.Place()
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPlaceThenUnchangedThenANewerReleaseThenADamagedTree(t *testing.T) {
	r := request(t, "")
	res := place(t, r)
	if !res.Changed || res.Skills != 2 || res.Agents != 2 {
		t.Fatalf("first place: %+v", res)
	}
	for _, p := range []string{"skills/s-map/scripts/tools.py", "agents/x-reader.md", "pi/agents/x-writer.md", "opencode/agents.json", "opencode/plugin/index.js", ".claude-plugin/plugin.json", "placed.json"} {
		if _, err := os.Stat(filepath.Join(r.Root, Dir, filepath.FromSlash(p))); err != nil {
			t.Errorf("not placed: %s", p)
		}
	}
	if got := read(t, r, ".claude-plugin/plugin.json"); !strings.Contains(got, `"name": "fomo"`) {
		t.Errorf("plugin.json must name the plugin fomo:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(r.Root, Dir, ".claude-plugin", "marketplace.json")); err == nil {
		t.Error("a marketplace file was placed")
	}
	if _, err := os.Stat(filepath.Join(r.Root, Dir, "skills", "s-opt")); err == nil {
		t.Error("an optional skill nothing asked for was placed")
	}
	if rec, whole := Current(r.Root, false); !whole || rec.Package != "v1.0.0" || rec.Commit != "abc1" {
		t.Errorf("record = %+v whole=%v", rec, whole)
	}
	mark := time.Now().Add(-time.Hour)
	filepath.Walk(filepath.Join(r.Root, Dir), func(p string, info os.FileInfo, err error) error {
		return os.Chtimes(p, mark, mark)
	})
	if res := place(t, r); res.Changed {
		t.Error("a second run with nothing changed wrote")
	}
	if info, _ := os.Stat(filepath.Join(r.Root, Dir, "placed.json")); !info.ModTime().Equal(mark) {
		t.Error("a second run with nothing changed touched placed.json")
	}

	older := read(t, r, "skills/s-map/SKILL.md")
	os.WriteFile(filepath.Join(r.Root, Dir, "stale.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(r.Root, Dir, ".claude-plugin", "marketplace.json"), []byte("{}"), 0o644) // an earlier release's
	r.Package = pkgDir(t, "2")
	r.Package.Ref = "v1.1.0"
	if res := place(t, r); !res.Changed || read(t, r, "skills/s-map/SKILL.md") == older {
		t.Error("a newer release did not replace the tree")
	}
	if _, err := os.Stat(filepath.Join(r.Root, Dir, "stale.txt")); err == nil {
		t.Error("the swap kept a file the new tree does not have")
	}
	if _, err := os.Stat(filepath.Join(r.Root, Dir, ".claude-plugin", "marketplace.json")); err == nil {
		t.Error("the swap kept an earlier release's marketplace.json")
	}
	if _, err := os.Stat(filepath.Join(r.Root, Dir+".old")); err == nil {
		t.Error("the old tree was left beside .fomo")
	}

	for _, damage := range []func(string){
		func(p string) { os.WriteFile(p, []byte("changed"), 0o644) },
		func(p string) { os.Remove(p) },
	} {
		damage(filepath.Join(r.Root, Dir, "agents", "x-reader.md"))
		if _, whole := Current(r.Root, false); whole {
			t.Fatal("a damaged tree was called whole")
		}
		if res := place(t, r); !res.Changed {
			t.Error("a damaged tree was reported as unchanged")
		}
		if _, whole := Current(r.Root, false); !whole {
			t.Error("the tree was not rebuilt")
		}
	}
}

func TestPythonBytecodeBesideThePlacedScriptsChangesNothing(t *testing.T) {
	r := request(t, "")
	// The package's own bytecode is not placed.
	os.MkdirAll(filepath.Join(r.Package.Dir, "skills", "s-map", "scripts", "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(r.Package.Dir, "skills", "s-map", "scripts", "__pycache__", "tools.cpython-312.pyc"), []byte("pkg"), 0o644)
	place(t, r)
	if _, err := os.Stat(filepath.Join(r.Root, Dir, "skills", "s-map", "scripts", "__pycache__")); err == nil {
		t.Error("the package's __pycache__ was placed")
	}
	// What importing the placed scripts writes: a __pycache__ folder, and a .pyc beside a script (Python 2's layout).
	scripts := filepath.Join(r.Root, Dir, "skills", "s-map", "scripts")
	os.MkdirAll(filepath.Join(scripts, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(scripts, "__pycache__", "tools.cpython-312.pyc"), []byte("bytecode"), 0o644)
	os.WriteFile(filepath.Join(scripts, "tools.pyc"), []byte("bytecode"), 0o644)
	if _, whole := Current(r.Root, false); !whole {
		t.Error("bytecode beside the scripts made the tree not whole")
	}
	if res := place(t, r); res.Changed {
		t.Error("bytecode beside the scripts made the next run place .fomo again")
	}
	if _, err := os.Stat(filepath.Join(scripts, "__pycache__", "tools.cpython-312.pyc")); err != nil {
		t.Error("an unchanged run removed the bytecode")
	}
	// Any other extra file still counts.
	os.WriteFile(filepath.Join(scripts, "extra.py"), []byte("x"), 0o644)
	if res := place(t, r); !res.Changed {
		t.Error("an extra file beside the scripts was reported as unchanged")
	}
}

func TestHarnessModelsLimitsOptionalSkillsAndNotes(t *testing.T) {
	r := request(t, `[agents]
optional = ["s-opt"]
[agents.claude]
model = "opus"
[agents.claude.models]
x-writer = "sonnet"
[agents.opencode.models]
x-reader = "openai/gpt-6"
x-writer = "gpt-6"
x-nobody = "openai/x"
[agents.pi.models]
x-reader = "openai/small"
`)
	res := place(t, r)
	if read(t, r, "skills/s-opt/SKILL.md") != "optional" || res.Skills != 3 {
		t.Errorf("the optional skill was not placed: %+v", res)
	}
	if got := read(t, r, "agents/x-writer.md"); !strings.Contains(got, "model: sonnet\n---") {
		t.Errorf("claude writer lacks its model:\n%s", got)
	}
	if got := read(t, r, "agents/x-reader.md"); strings.Contains(got, "model:") || strings.Contains(got, "bash") {
		t.Errorf("claude reader must be as shipped (its limit is the package's own disallowedTools):\n%s", got)
	}
	if got := read(t, r, "pi/agents/x-reader.md"); !strings.Contains(got, `model: "openai/small"`) {
		t.Errorf("pi reader lacks its model:\n%s", got)
	}
	var oc struct {
		Agents []struct {
			ID    string `json:"id"`
			Model *struct{ ProviderID, ID string }
			Perms []struct{ Action, Resource, Effect string } `json:"permissions"`
		}
	}
	text := read(t, r, "opencode/agents.json")
	if err := json.Unmarshal([]byte(text), &oc); err != nil || len(oc.Agents) != 2 {
		t.Fatalf("agents.json: %v\n%s", err, text)
	}
	if rd := oc.Agents[0]; rd.ID != "x-reader" || rd.Model == nil || rd.Model.ProviderID != "openai" || rd.Perms[1].Action != "bash" {
		t.Errorf("opencode reader: %+v", rd)
	}
	if wr := oc.Agents[1]; wr.Model != nil || len(wr.Perms) != 1 {
		t.Errorf("opencode writer has a bad model, so it keeps the default and has no bash limit: %+v", wr)
	}
	if strings.Contains(text, "inheritSkills") || strings.Contains(text, "disallowedTools") {
		t.Error("a Claude-only key reached agents.json")
	}
	js := read(t, r, "opencode/plugin/index.js")
	if js != string(openCodePlugin) || !strings.Contains(js, "projectDefines") {
		t.Error("the plugin is not the embedded file")
	}
	all := strings.Join(append(res.Notes, res.Warnings...), "\n")
	for _, want := range []string{"models names agent x-nobody", `agent x-writer: model "gpt-6" is not provider/model`} {
		if !strings.Contains(all, want) {
			t.Errorf("no line says %q:\n%s", want, all)
		}
	}
	r.Config.Optional = []string{"s-gone"}
	if _, err := r.Place(); err == nil || !strings.Contains(err.Error(), "s-gone") {
		t.Errorf("an optional skill the package lacks was not refused by name: %v", err)
	}
}

func TestSwapRecoversFromEachInterruptionAndKeepsTheOldTreeWhenARenameIsRefused(t *testing.T) {
	r := request(t, "")
	place(t, r)
	fomo, old, staging := filepath.Join(r.Root, Dir), filepath.Join(r.Root, Dir+".old"), filepath.Join(r.Root, Dir+".new")

	// Killed between the two renames: only .fomo.old holds a tree, and a half-built .fomo.new is beside it.
	os.Rename(fomo, old)
	os.MkdirAll(staging, 0o755)
	os.WriteFile(filepath.Join(staging, "half"), []byte("x"), 0o644)
	place(t, r)
	if _, whole := Current(r.Root, false); !whole {
		t.Error("the tree was not whole after a swap killed between its renames")
	}
	// Killed after the second rename: .fomo is new, .fomo.old is the leftover.
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "left"), []byte("x"), 0o644)
	if err := r.Recover(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the leftover .fomo.old was kept")
	}
	if _, whole := Current(r.Root, false); !whole {
		t.Error("recovery damaged the tree")
	}

	// A refused rename (Windows: a process holds something inside .fomo): the old tree stays, and no staging is left.
	r.Package = pkgDir(t, "2")
	for n := 1; n <= 2; n++ {
		calls := 0
		r.Rename = func(a, b string) error {
			if calls++; calls == n {
				return errors.New("refused")
			}
			return os.Rename(a, b)
		}
		if _, err := r.Place(); err == nil || !strings.Contains(err.Error(), "kept as it was") {
			t.Fatalf("rename %d refused: %v", n, err)
		}
		if rec, whole := Current(r.Root, false); !whole || rec.Commit != "abc1" {
			t.Errorf("rename %d refused: the old tree was not kept: %+v %v", n, rec, whole)
		}
		for _, leftover := range []string{old, staging} {
			if _, err := os.Stat(leftover); err == nil {
				t.Errorf("rename %d refused: %s left behind", n, leftover)
			}
		}
	}
}

func TestPathKeyFoldsCaseOnlyWhereTheFileSystemDoes(t *testing.T) {
	if PathKey("Skills/Map/A.md", false) != "Skills/Map/A.md" || PathKey("Skills/Map/A.md", true) != "skills/map/a.md" {
		t.Error("path key")
	}
	r := request(t, "")
	place(t, r)
	// The tree as a case-insensitive file system hands it back: same files, other spelling.
	os.Rename(filepath.Join(r.Root, Dir, "agents"), filepath.Join(r.Root, Dir, "agents-tmp"))
	os.Rename(filepath.Join(r.Root, Dir, "agents-tmp"), filepath.Join(r.Root, Dir, "AGENTS"))
	if _, whole := Current(r.Root, true); !whole {
		t.Error("folded: the same files in another case were not the same")
	}
	if _, whole := Current(r.Root, false); whole {
		t.Error("not folded: another case was taken for the same file")
	}
}

func TestLockWaitsForAnotherRunAndAKilledRunLeavesNoLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), LockFile)
	cmd := exec.Command(os.Args[0], "-test.run=TestLockHolder")
	cmd.Env = append(os.Environ(), "FOMO_LOCK_HOLDER="+path)
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := stdout.Read(buf); err != nil || string(buf) != "held\n" {
		t.Fatalf("the holder did not take the lock: %q %v", buf, err)
	}
	if _, err := AcquireLock(path, 100*time.Millisecond); err == nil {
		t.Fatal("a second run took a lock another process holds")
	}
	cmd.Process.Kill()
	cmd.Wait()
	l, err := AcquireLock(path, 5*time.Second)
	if err != nil {
		t.Fatalf("a killed run's lock blocked the next run: %v", err)
	}
	l.Release()
}

// TestLockHolder is the other process of the test above: it takes the lock and waits to be killed.
func TestLockHolder(t *testing.T) {
	path := os.Getenv("FOMO_LOCK_HOLDER")
	if path == "" {
		t.Skip("run by the lock test")
	}
	if _, err := AcquireLock(path, time.Second); err != nil {
		os.Exit(1)
	}
	os.Stdout.WriteString("held\n")
	time.Sleep(time.Minute)
}

// The orchestrator model reaches the OpenCode plugin as primary_model, with its level as a variant; none when unset.
func TestAgentsJSONCarriesThePrimaryModel(t *testing.T) {
	for _, c := range []struct{ cfg, want string }{
		{"[agents.opencode]\nmodel = \"openai/gpt-6:high\"\n", `"primary_model": {` + "\n" + `    "providerID": "openai",` + "\n" + `    "id": "gpt-6",` + "\n" + `    "variant": "high"`},
		{"", ""},
	} {
		r := request(t, c.cfg)
		place(t, r)
		text := read(t, r, "opencode/agents.json")
		if c.want == "" && strings.Contains(text, "primary_model") || !strings.Contains(text, c.want) {
			t.Errorf("config %q: agents.json:\n%s", c.cfg, text)
		}
	}
	r := request(t, "[agents.opencode]\nmodel = \"gpt-6\"\n")
	res := place(t, r)
	if strings.Contains(read(t, r, "opencode/agents.json"), "primary_model") || !strings.Contains(strings.Join(res.Warnings, "\n"), "is not provider/model") {
		t.Errorf("a bad orchestrator model should warn and be left out: %v", res.Warnings)
	}
}

// OpenCode's built-in subagents take a model from [agents.opencode.models]; another name that is no package agent is noted.
func TestBuiltinAgentModelsReachAgentsJSON(t *testing.T) {
	r := request(t, "[agents.opencode.models]\nexplore = \"openai/small:low\"\ngeneral = \"bad\"\nbuild = \"openai/x\"\n")
	res := place(t, r)
	var oc struct {
		Builtin []struct {
			ID    string
			Model struct{ ProviderID, ID, Variant string }
		} `json:"builtin_agents"`
	}
	if err := json.Unmarshal([]byte(read(t, r, "opencode/agents.json")), &oc); err != nil || len(oc.Builtin) != 1 || oc.Builtin[0].ID != "explore" || oc.Builtin[0].Model.ID != "small" || oc.Builtin[0].Model.Variant != "low" {
		t.Errorf("builtin_agents: %v %+v", err, oc.Builtin)
	}
	all := strings.Join(append(res.Notes, res.Warnings...), "\n")
	if strings.Contains(all, "names agent explore") || !strings.Contains(all, "models names agent build, which neither the package nor opencode has") || !strings.Contains(all, "agent general: model") {
		t.Errorf("notes: %s", all)
	}
}

// FOMO-90: PIModel renames PI's models only, in its agents and in the entries the model check reads.
func TestPIModelRenamesPIsModelsOnly(t *testing.T) {
	r := request(t, `[agents.pi]
model = "openai/big:high"
[agents.pi.models]
x-reader = "openai/small"
[agents.opencode.models]
x-reader = "openai/small"
[agents.claude.models]
x-reader = "sonnet"
`)
	r.PIModel = func(m string) string { return "codex:" + m }
	res := place(t, r)
	if got := read(t, r, "pi/agents/x-reader.md"); !strings.Contains(got, `model: "codex:openai/small"`) {
		t.Errorf("pi reader:\n%s", got)
	}
	if got := read(t, r, "opencode/agents.json"); strings.Contains(got, "codex:") {
		t.Errorf("opencode was renamed:\n%s", got)
	}
	if got := read(t, r, "agents/x-reader.md"); !strings.Contains(got, "model: sonnet\n") {
		t.Errorf("claude reader:\n%s", got)
	}
	var pi []string
	for _, e := range res.Entries {
		if e.Harness == "pi" {
			pi = append(pi, e.Agent+"="+e.Model)
		} else if strings.Contains(e.Model, "codex:") {
			t.Errorf("entry %+v was renamed", e)
		}
	}
	if want := []string{"x-reader=codex:openai/small", "=codex:openai/big:high"}; !slices.Equal(pi, want) {
		t.Errorf("pi entries %q, want %q", pi, want)
	}
}
