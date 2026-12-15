package planconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func project(t *testing.T, factory string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte(factory), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadRefusesNamingTheKey(t *testing.T) {
	cases := map[string]struct{ toml, want string }{
		"no table":        {`linear_team = "X"`, "no [plan] table"},
		"no worktrees":    {"[plan]\nbase = \"main\"", "[plan] worktrees is missing"},
		"no base":         {"[plan]\nworktrees = \"../w\"", "[plan] base is missing"},
		"table, no class": {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\nkey_table = \"k.toml\"", "key_class, which is missing"},
		"data, no key":    {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\ndata = \"../d\"", "data needs data_key"},
		"data key alone":  {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\ndata_key = \"D\"", "data_key needs data, which is missing"},
		"typo":            {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\nworktree = \"x\"", "unknown key plan.worktree"},
		"copy outside":    {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\n[[plan.copy]]\npath = \"../x\"", "copy[0].path"},
		"copy no path":    {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\n[[plan.copy]]\nos = [\"linux\"]", "copy[0].path is missing"},
		"copy bad os":     {"[plan]\nworktrees = \"../w\"\nbase = \"main\"\n[[plan.copy]]\npath = \"a\"\nos = [\"amiga\"]", "copy[0].os"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(project(t, c.toml))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestLoadAndKeyClasses(t *testing.T) {
	dir := project(t, "[plan]\nworktrees = \"../worktrees\"\nbase = \"main\"\nkey_table = \"cfg/keys.toml\"\nkey_class = \"place\"\n[[plan.copy]]\npath = \"bin\"\nos = [\"windows\"]\nrequired = true\n")
	if err := os.MkdirAll(filepath.Join(dir, "cfg"), 0o755); err != nil {
		t.Fatal(err)
	}
	table := "[keys]\nSECRETS_FILES = { class = \"place\" }\nCAP = { class = \"setting\", default = 10.00 }\nTOKEN = { class = \"secret\" }\n"
	if err := os.WriteFile(filepath.Join(dir, "cfg", "keys.toml"), []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Worktrees != "../worktrees" || len(p.Copy) != 1 || !p.Copy[0].Required || p.Copy[0].OS[0] != "windows" {
		t.Fatalf("read %+v", p)
	}
	classes, err := p.KeyClasses(dir)
	if err != nil || classes["TOKEN"] != "secret" || classes["SECRETS_FILES"] != "place" || classes["CAP"] != "setting" {
		t.Fatalf("classes %v, %v", classes, err)
	}
	if _, err := (Plan{KeyTable: "gone.toml", KeyClass: "place"}).KeyClasses(dir); err == nil || !strings.Contains(err.Error(), "key_table") {
		t.Fatalf("a missing key table gave %v", err)
	}
}

func TestExpandEachPlaceholderAndRefusesSecrets(t *testing.T) {
	e := Expander{
		Vars:     map[string]string{"plan": "p1", "branch": "wip/p1", "target": "main", "worktree": "/w/p1"},
		Env:      map[string]string{"INTERP": "/opt/py", "TOKEN": "s3cret"},
		Classes:  map[string]string{"INTERP": "place", "TOKEN": "secret", "CAP": "setting"},
		KeyClass: "place",
	}
	got, err := e.Expand("{INTERP} run {plan} {branch} {target} {worktree} {{literal}}")
	if err != nil || got != "/opt/py run p1 wip/p1 main /w/p1 {literal}" {
		t.Fatalf("got %q, %v", got, err)
	}
	for text, want := range map[string]string{
		"{TOKEN}":   `class is "secret"`,
		"{CAP}":     `class is "setting"`,
		"{MISSING}": "not a key of the key table",
		"{nope}":    "unknown",
		"{plan":     "no closing",
		"a}":        "no opening",
	} {
		if out, err := e.Expand(text); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "s3cret") || out != "" {
			t.Errorf("%s: got %q, %v; want an error containing %q", text, out, err, want)
		}
	}
	e.Env = map[string]string{}
	if _, err := e.Expand("{INTERP}"); err == nil || !strings.Contains(err.Error(), "not set in the worktree's .env") {
		t.Errorf("an unset key gave %v", err)
	}
}
