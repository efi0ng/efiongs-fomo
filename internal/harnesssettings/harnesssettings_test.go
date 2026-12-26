package harnesssettings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

type rig struct {
	t                  *testing.T
	home, temp, parent string
}

func newRig(t *testing.T) rig {
	root := t.TempDir()
	r := rig{t, filepath.Join(root, "home"), filepath.Join(root, "tmp"), filepath.Join(root, "work")}
	for _, d := range []string{r.home, r.temp, r.parent} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// clone makes a clone folder with a factory.toml of body.
func (r rig) clone(name, body string) string {
	dir := filepath.Join(r.parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.put(filepath.Join(dir, "factory.toml"), body)
	return dir
}

func (r rig) put(path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r rig) in(clones ...string) Input {
	return System(r.home, r.temp, clones)
}

func (r rig) file(rel ...string) string { return filepath.Join(append([]string{r.home}, rel...)...) }

func (r rig) read(rel ...string) map[string]any {
	data, err := os.ReadFile(r.file(rel...))
	if err != nil {
		r.t.Fatal(err)
	}
	var o map[string]any
	if err := json.Unmarshal(data, &o); err != nil {
		r.t.Fatal(err)
	}
	return o
}

func folderToml(dirs ...string) string {
	quoted := make([]string, len(dirs))
	for i, d := range dirs {
		b, _ := json.Marshal(filepath.ToSlash(d))
		quoted[i] = string(b)
	}
	list := strings.Join(quoted, ", ")
	system := "linux"
	if runtime.GOOS == "windows" {
		system = "windows"
	}
	return "[agents.opencode]\nmodel = \"prov/model:high\"\n[account.folders]\n" + system + " = [" + list + "]\n"
}

func claudeFolders(r rig) []any {
	return r.read(".claude", "settings.json")["permissions"].(map[string]any)["additionalDirectories"].([]any)
}

func opencodeFolders(r rig) []string {
	var got []string
	for k := range r.read(".config", "opencode", "opencode.json")["permission"].(map[string]any)["external_directory"].(map[string]any) {
		got = append(got, strings.TrimSuffix(k, "/**"))
	}
	return got
}

func TestBothFilesHoldTheSameFoldersEachProductsIncluded(t *testing.T) {
	r := newRig(t)
	extraA := filepath.Join(filepath.VolumeName(r.parent)+string(filepath.Separator), "extra-a")
	a := r.clone("a", folderToml(extraA))
	b := r.clone("b", "[account.folders]\nlinux = []\n")
	if _, err := Write(r.in(a, b)); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.ToSlash(r.parent), filepath.ToSlash(extraA), filepath.ToSlash(filepath.Join(r.temp, Disposable))}
	var got []string
	for _, f := range claudeFolders(r) {
		got = append(got, f.(string))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("claude folders = %v, want %v", got, want)
	}
	oc := opencodeFolders(r)
	if len(oc) != len(want) {
		t.Fatalf("opencode folders = %v, want %v", oc, want)
	}
	for _, w := range want {
		found := false
		for _, o := range oc {
			found = found || o == w
		}
		if !found {
			t.Fatalf("opencode folders = %v lack %s", oc, w)
		}
	}
	opencode := r.read(".config", "opencode", "opencode.json")
	if opencode["model"] != "prov/model" {
		t.Fatalf("model = %v, want the first clone's without its level", opencode["model"])
	}
	for _, f := range []string{".claude.json", ".claude/settings.json", ".config/opencode/opencode.json"} {
		if _, ok := r.read(filepath.FromSlash(f))["apiKey"]; ok {
			t.Fatalf("%s holds an apiKey", f)
		}
	}
	trusted := r.read(".claude.json")["projects"].(map[string]any)
	if len(trusted) != 2 {
		t.Fatalf("trusted clones = %v, want both", trusted)
	}
}

func TestADroppedFolderGoesAndOtherKeysStay(t *testing.T) {
	r := newRig(t)
	dropped := filepath.Join(filepath.VolumeName(r.parent)+string(filepath.Separator), "dropped")
	c := r.clone("a", folderToml(dropped))
	if _, err := Write(r.in(c)); err != nil {
		t.Fatal(err)
	}
	// A harness and a person add their own keys, beside and below the Factory's.
	r.put(r.file(".claude.json"), `{"hasCompletedOnboarding": true, "userID": "u1", "numStartups": 12345678901234567890, "projects": {"/elsewhere": {"allowedTools": ["x"]}}}`)
	r.put(r.file(".claude", "settings.json"), `{"model": "opus", "permissions": {"allow": ["Bash(ls)"], "additionalDirectories": ["`+filepath.ToSlash(dropped)+`"]}}`)
	r.put(r.file(".config", "opencode", "opencode.json"), `{"theme": "tokyo", "apiKey": "mine", "permission": {"bash": "ask"}}`)
	r.put(c+"/factory.toml", "[agents.opencode]\nmodel = \"prov/model\"\n")
	if _, err := Write(r.in(c)); err != nil {
		t.Fatal(err)
	}
	for _, f := range claudeFolders(r) {
		if f == filepath.ToSlash(dropped) {
			t.Fatalf("claude still allows %s", dropped)
		}
	}
	for _, f := range opencodeFolders(r) {
		if f == filepath.ToSlash(dropped) {
			t.Fatalf("opencode still allows %s", dropped)
		}
	}
	claude := r.read(".claude.json")
	if claude["userID"] != "u1" || claude["projects"].(map[string]any)["/elsewhere"] == nil {
		t.Fatalf(".claude.json lost a key: %v", claude)
	}
	if data, _ := os.ReadFile(r.file(".claude.json")); !strings.Contains(string(data), "12345678901234567890") {
		t.Fatalf("a number was changed: %s", data)
	}
	settings := r.read(".claude", "settings.json")
	if settings["model"] != "opus" || settings["permissions"].(map[string]any)["allow"] == nil {
		t.Fatalf("settings.json lost a key: %v", settings)
	}
	oc := r.read(".config", "opencode", "opencode.json")
	if oc["theme"] != "tokyo" || oc["apiKey"] != "mine" || oc["permission"].(map[string]any)["bash"] != "ask" {
		t.Fatalf("opencode.json lost a key: %v", oc)
	}
}

func TestTheHomeFolderIsRefusedInEachWayItCanEnter(t *testing.T) {
	cases := map[string]func(r rig) Input{
		"a clone's parent is the home folder": func(r rig) Input {
			dir := filepath.Join(r.home, "clone")
			r.put(filepath.Join(dir, "factory.toml"), "")
			return r.in(dir)
		},
		"a clone's parent holds the home folder": func(r rig) Input {
			r.home = filepath.Join(r.parent, "deep", "home")
			dir := filepath.Join(r.parent, "clone")
			r.put(filepath.Join(dir, "factory.toml"), "")
			in := r.in(dir)
			in.Home = r.home
			return in
		},
		"a product's folder is the home folder": func(r rig) Input {
			return r.in(r.clone("a", folderToml(r.home)))
		},
		"a product's folder holds the home folder": func(r rig) Input {
			return r.in(r.clone("a", folderToml(filepath.Dir(r.home))))
		},
		"a link leads to the home folder": func(r rig) Input {
			link := filepath.Join(r.parent, "link")
			if err := os.Symlink(r.home, link); err != nil {
				t.Skip("no symbolic links here")
			}
			return r.in(r.clone("a", folderToml(link)))
		},
		"the temp folder's disposable folder holds the home folder": func(r rig) Input {
			in := r.in(r.clone("a", ""))
			in.Home = filepath.Join(r.temp, Disposable, "home")
			return in
		},
	}
	for name, make := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			in := make(r)
			changed, err := Write(in)
			if err == nil || !strings.Contains(err.Error(), "home folder") {
				t.Fatalf("Write = %v, %v; want a refusal naming the home folder", changed, err)
			}
			if _, statErr := os.Stat(filepath.Join(in.Home, ".claude.json")); statErr == nil {
				t.Fatal("a file was written")
			}
		})
	}
}

func TestOneUnusableFileMeansNoFileIsWritten(t *testing.T) {
	for name, bad := range map[string]string{"not JSON": "{oops", "an array": "[1]", "text after the object": "{} {}", "null": "null", "a closing bracket after the object": "{}]"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			c := r.clone("a", "")
			oc := r.file(".config", "opencode", "opencode.json") // the last file: the other two are ready before it is read
			r.put(oc, bad)
			if _, err := Write(r.in(c)); err == nil || !strings.Contains(err.Error(), oc) {
				t.Fatalf("Write error = %v, want one naming %s", err, oc)
			}
			if data, _ := os.ReadFile(oc); string(data) != bad {
				t.Fatalf("the file changed: %q", data)
			}
			for _, f := range []string{r.file(".claude.json"), r.file(".claude", "settings.json")} {
				if _, err := os.Stat(f); err == nil {
					t.Fatalf("%s was written", f)
				}
			}
		})
	}
}

func TestASecondRunChangesNothing(t *testing.T) {
	r := newRig(t)
	c := r.clone("a", folderToml())
	first, err := Write(r.in(c))
	if err != nil || len(first) != 3 {
		t.Fatalf("first run = %v, %v; want 3 files", first, err)
	}
	// A person's reformatting is no difference.
	r.put(r.file(".claude", "settings.json"), strings.ReplaceAll(string(mustRead(t, r.file(".claude", "settings.json"))), "\n ", "\n\t"))
	before := stamps(t, r)
	second, err := Write(r.in(c))
	if err != nil || len(second) != 0 {
		t.Fatalf("second run = %v, %v; want nothing", second, err)
	}
	if !reflect.DeepEqual(before, stamps(t, r)) {
		t.Fatal("a file was touched")
	}
}

func mustRead(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func stamps(t *testing.T, r rig) map[string]string {
	out := map[string]string{}
	for _, f := range []string{r.file(".claude.json"), r.file(".claude", "settings.json"), r.file(".config", "opencode", "opencode.json")} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		out[f] = info.ModTime().String() + string(mustRead(t, f))
	}
	return out
}

func TestAScalarOpenCodePermissionStaysAsTheWildcardRule(t *testing.T) {
	r := newRig(t)
	c := r.clone("a", "")
	r.put(r.file(".config", "opencode", "opencode.json"), `{"permission":"deny"}`)
	if _, err := Write(r.in(c)); err != nil {
		t.Fatal(err)
	}
	p, _ := r.read(".config", "opencode", "opencode.json")["permission"].(map[string]any)
	if p["*"] != "deny" || p["question"] != "deny" || p["external_directory"] == nil {
		t.Fatalf("permission = %v, want the owner's deny as * beside the Factory's rules", p)
	}
}

func TestTheDenyRulesAreWrittenInEachSystemsForm(t *testing.T) {
	folders := []string{"secrets", "logins", "ci", "backup", "keys", "state"}
	for _, c := range []struct {
		name, goos, home string
		env              map[string]string
		prefix           string // what a rule's path starts with, before the folder
		opencode         string // the same for OpenCode
	}{
		{"linux", "linux", "/home/me", nil, "~/.config/efiongs-fomo/", "~/.config/efiongs-fomo/"},
		{"mac", "darwin", "/Users/me", nil, "~/Library/Application Support/efiongs-fomo/", "~/Library/Application Support/efiongs-fomo/"},
		// The form Claude Code already honours on Windows.
		{"windows", "windows", "C:/Users/me", map[string]string{"LOCALAPPDATA": "C:/Users/me/AppData/Local"}, "~/AppData/Local/efiongs-fomo/", "~/AppData/Local/efiongs-fomo/"},
		{"linux, base outside home", "linux", "/home/me", map[string]string{"XDG_CONFIG_HOME": "/srv/cfg"}, "//srv/cfg/efiongs-fomo/", "/srv/cfg/efiongs-fomo/"},
		{"windows, base on another drive", "windows", "C:/Users/me", map[string]string{"LOCALAPPDATA": "D:/Local"}, "//d/Local/efiongs-fomo/", "D:/Local/efiongs-fomo/"},
	} {
		m := machineOf(c.goos, c.home, c.env)
		got, err := secretFolders(Input{Home: c.home, Machine: m})
		if err != nil || len(got) != len(folders) {
			t.Fatalf("%s: %v, %v", c.name, got, err)
		}
		for i, f := range folders {
			want := f + "/**"
			if f == "state" {
				want = "state/**"
			}
			if got[i].claude != c.prefix+want || got[i].opencode != c.opencode+want {
				t.Errorf("%s %s: %+v, want %q and %q", c.name, f, got[i], c.prefix+want, c.opencode+want)
			}
		}
	}
}

func machineOf(goos, home string, env map[string]string) machinedir.System {
	return machinedir.System{GOOS: goos, Getenv: func(k string) string { return env[k] }, Home: func() (string, error) { return home, nil }}
}

func TestTheFactoryAddsItsDenyRulesAndKeepsThePersonsOwn(t *testing.T) {
	r := newRig(t)
	c := r.clone("a", "")
	// The person's rules are in an order that sorting would change; the last matching rule wins.
	r.put(r.file(".claude", "settings.json"), `{"model":"x","permissions":{"deny":["Read(~/mine/**)"],"allow":["Bash(ls)"]}}`)
	r.put(r.file(".config", "opencode", "opencode.json"), `{"permission":{"read":{"~/mine/**":"deny","*":"allow"},"edit":"ask"}}`)
	in := r.in(c)
	if _, err := Write(in); err != nil {
		t.Fatal(err)
	}
	// Each rule as the harness writes it: under the home folder, `~/` and the base's own path from the system's folders.
	secrets, _ := in.Machine.Secrets()
	state, _ := in.Machine.State("")
	ci, _ := in.Machine.CI()
	keys, _ := in.Machine.Keys()
	under := func(dir string) string {
		rel, err := filepath.Rel(r.home, dir)
		if err != nil {
			t.Fatal(err)
		}
		return "~/" + filepath.ToSlash(rel) + "/**"
	}
	claude := r.read(".claude", "settings.json")
	perms, _ := claude["permissions"].(map[string]any)
	deny, _ := perms["deny"].([]any)
	if len(deny) != 1+12 || deny[0] != "Read(~/mine/**)" || claude["model"] != "x" || perms["allow"] == nil {
		t.Fatalf("claude settings = %v, want the person's rule and keys kept beside 12 of the Factory's", claude)
	}
	for _, rule := range []string{"Read(" + under(secrets) + ")", "Edit(" + under(state) + ")"} {
		if !slices.Contains(deny, any(rule)) {
			t.Errorf("deny lacks %s: %v", rule, deny)
		}
	}
	perm, _ := r.read(".config", "opencode", "opencode.json")["permission"].(map[string]any)
	read, _ := perm["read"].(map[string]any)
	edit, _ := perm["edit"].(map[string]any)
	if read["*"] != "allow" || read["~/mine/**"] != "deny" || read[under(keys)] != "deny" || len(read) != 2+6 {
		t.Errorf("read rules = %v", read)
	}
	if edit["*"] != "ask" || edit[under(ci)] != "deny" || len(edit) != 1+6 {
		t.Errorf("edit rules = %v", edit)
	}
	text, err := os.ReadFile(r.file(".config", "opencode", "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, readText, _ := strings.Cut(string(text), `"read": {`)
	if mine, wild, ours := strings.Index(readText, `"~/mine/**"`), strings.Index(readText, `"*": "allow"`), strings.Index(readText, `"`+under(keys)+`"`); !(mine >= 0 && mine < wild && wild < ours) {
		t.Errorf("the person's rules were reordered or the Factory's do not come last (%d, %d, %d):\n%s", mine, wild, ours, readText)
	}
	if again, err := Write(r.in(c)); err != nil || len(again) != 0 {
		t.Fatalf("a second run = %v, %v; want nothing", again, err)
	}
}

// Claim 6 of FOMO-411: the Floor manager's place is trusted in Claude Code only while it exists, so its first start
// gives no prompt and a machine with no place gets no entry for one.
func TestSettingsTrustTheFloorManagersPlaceOnlyWhileItExists(t *testing.T) {
	r := newRig(t)
	clone := r.clone("a", folderToml())
	place := filepath.ToSlash(fmplace.Dir(r.home))
	trusted := func() bool {
		projects, _ := r.read(".claude.json")["projects"].(map[string]any)
		entry, _ := projects[place].(map[string]any)
		return entry["hasTrustDialogAccepted"] == true
	}
	if _, err := Write(r.in(clone)); err != nil {
		t.Fatal(err)
	}
	if trusted() {
		t.Fatal("the place is trusted although it does not exist")
	}
	if err := os.MkdirAll(fmplace.Dir(r.home), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(r.in(clone)); err != nil {
		t.Fatal(err)
	}
	if !trusted() {
		t.Fatal("the place exists and is not trusted")
	}
	if err := os.RemoveAll(fmplace.Dir(r.home)); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(r.in(clone)); err != nil {
		t.Fatal(err)
	}
	if trusted() {
		t.Fatal("the place is gone and is still trusted")
	}
}
