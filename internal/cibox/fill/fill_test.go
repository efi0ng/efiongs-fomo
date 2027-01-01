package fill_test

import (
	"context"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/fill"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/check"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
)

// Claim: what one computer imports reaches an added one as files its readers take, with that computer's own paths; before
// it is added it gets nothing secret; the repository holds nothing readable; no line shows a value.
func TestAnAddedComputerIsFilledWithEveryFile(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	noValueIn(t, r.root)
	if found, _, err := opsrepo.Check(r.root); err != nil || len(found) > 0 {
		t.Fatalf("the repository: %v %v", found, err)
	}
	imported := first.out.String()
	// The key the first keeps outside its keys folder: the keys folder has a copy, its own setting and file stay.
	if status := first.status(); !strings.Contains(status, "nothing is missing and nothing differs") {
		t.Error("after its own import:", status)
	}
	elsewhere := filepath.Join(first.home, "my", "pages-key")
	if !strings.Contains(read(t, first.path("secrets", "settings.env")), "PAGES_KEY_FILE="+elsewhere+"\n") || read(t, first.path("keys", "pages-key")) != read(t, elsewhere) || !strings.Contains(imported, "copied into the keys folder") {
		t.Error("the copy of a key kept elsewhere:", imported)
	}

	second := r.computer("pc")
	words := second.keys()
	if err := second.setUp(fill.Options{}); err != nil || !strings.Contains(second.out.String(), "cannot open the secrets yet") {
		t.Fatal(err, second.out.String())
	}
	if _, err := os.Stat(second.path("secrets")); err == nil {
		t.Error("a computer that is not listed got files")
	}
	first.add(words)
	checkoutAsOnWindows(t, r.root)
	if err := second.setUp(fill.Options{}); err != nil {
		t.Fatal(err, second.out.String())
	}
	for file, want := range map[string]string{
		second.path("secrets", "settings.env"):                       "REGION=example-1\nPAGES_KEY_FILE=" + second.path("keys", "pages-key") + "\n",
		second.path("secrets", "secrets.env"):                        "SHARED_TOKEN=" + mark + "-shared\nQUOTED=" + `"` + mark + ` # kept"` + "\n",
		second.path("secrets", "settings.agent-one.env"):             "APP_KEY_FILE=" + second.path("keys", "one.pem") + "\n",
		second.path("secrets", "secrets.agent-one.env"):              "ONE_TOKEN=" + mark + "-one\n",
		second.path("secrets", "secrets.agent-eva.env"):              "EVA_TOKEN=" + mark + "-eva\n",
		second.path("keys", "one.pem"):                               mark + "-one-key\n",
		second.path("keys", "eva.pem"):                               mark + "-eva-key\n",
		second.path("keys", "pages-key"):                             mark + "-pages\n",
		second.path("denylist"):                                      mark + "-word\n",
		filepath.Join(second.home, ".ssh", "efiongs-fomo-ci-deploy"): mark + "-deploy\n",
		second.config("ci-box.toml"):                                 `box_file = "` + filepath.ToSlash(filepath.Join(r.root, "box.toml")) + "\"\n",
	} {
		got, err := os.ReadFile(file)
		if err != nil || string(got) != want {
			t.Errorf("%s: %v, %d bytes, not as wanted", file, err, len(got))
		}
	}
	if _, err := os.Stat(second.path("keys", "target-account")); err == nil {
		t.Error("a key that nothing names travelled")
	}
	if all := imported + second.out.String(); strings.Contains(all, mark) {
		t.Error("a line shows a value")
	}
	if err := second.setUp(fill.Options{}); err != nil || !strings.Contains(second.out.String(), "nothing is missing and nothing differs") {
		t.Error("a second fill:", err, second.out.String())
	}
}

// Claim: as agent-eva a fill writes the shared files and its own and nothing of agent-one's, however the identity is
// named; it changes and removes nothing; an identity the rights list does not name gets nothing.
func TestAnAgentGetsNothingOfAnothers(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	byEnvFile := r.added(first, "env-file")
	current := t.TempDir()
	write(t, filepath.Join(current, ".env"), "FOMO_IDENTITY=agent-eva\n")
	d := byEnvFile.deps()
	d.Dir = current
	if err := fill.SetUp(context.Background(), d, fill.Options{Name: byEnvFile.name}); err != nil {
		t.Fatal(err, byEnvFile.out.String())
	}
	byEnv := r.added(first, "environment")
	if err := byEnv.setUp(fill.Options{}, "FOMO_IDENTITY=agent-eva"); err != nil {
		t.Fatal(err, byEnv.out.String())
	}
	for _, c := range []*computer{byEnvFile, byEnv} {
		for _, file := range []string{c.path("secrets", "secrets.env"), c.path("secrets", "secrets.agent-eva.env"), c.path("keys", "eva.pem")} {
			if _, err := os.Stat(file); err != nil {
				t.Error("agent-eva lacks its own:", err)
			}
		}
		for file, text := range tree(t, c.home) {
			if strings.Contains(text, mark+"-one") || strings.Contains(filepath.Base(file), "agent-one") {
				t.Error("agent-eva was given " + file)
			}
		}
	}
	if !strings.Contains(byEnv.out.String(), "as agent-eva") || !strings.Contains(byEnv.out.String(), "not filled here") || !strings.Contains(byEnv.out.String(), "settings.env PAGES_KEY_FILE") {
		t.Error("a setting whose key it does not get is not named:", byEnv.out.String())
	}
	// A key this identity does not get, at a path of this computer's own, cannot be compared: it is not a difference.
	settings := byEnv.path("secrets", "settings.env")
	text, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	write(t, settings, regexp.MustCompile(`(?m)^PAGES_KEY_FILE=.*$`).ReplaceAllString(string(text), "PAGES_KEY_FILE=/somewhere/else/pages"))
	byEnv.out.Reset()
	if err := fill.Status(context.Background(), byEnv.deps("FOMO_IDENTITY=agent-eva")); err != nil {
		t.Fatal(err)
	}
	if status := byEnv.out.String(); strings.Contains(status, "differs, and is kept") || !strings.Contains(status, "not filled here") {
		t.Error("a key it cannot compare:", status)
	}
	// One folder below an agent's checkout is still that agent.
	checkout := t.TempDir()
	write(t, filepath.Join(checkout, ".git"), "gitdir: elsewhere\n")
	write(t, filepath.Join(checkout, ".env"), "FOMO_IDENTITY=agent-eva\n")
	write(t, filepath.Join(checkout, "a", "b", "file"), "")
	below := byEnv.deps()
	below.Dir = filepath.Join(checkout, "a", "b")
	before := tree(t, r.root)
	byEnv.out.Reset()
	if err := fill.Set(context.Background(), below, fill.Target{File: "secrets/identities/shared.env", Name: "SHARED_TOKEN"}, func() ([]byte, error) { return []byte("y"), nil }); err == nil {
		t.Error("from below its checkout agent-eva acted as the owner")
	}
	if !strings.HasPrefix(byEnv.out.String(), "acting as agent-eva") {
		t.Error("the first line does not say who:", byEnv.out.String())
	}
	d = byEnv.deps("FOMO_IDENTITY=agent-eva")
	value := func() ([]byte, error) { return []byte("x"), nil }
	if err := fill.Set(context.Background(), d, fill.Target{File: "secrets/identities/shared.env", Name: "SHARED_TOKEN"}, value); err == nil {
		t.Error("agent-eva changed a secret")
	}
	if err := fill.Remove(context.Background(), d, "mac"); err == nil {
		t.Error("agent-eva removed a computer")
	}
	if !maps.Equal(before, tree(t, r.root)) {
		t.Error("a refused command wrote to the repository")
	}
	stranger := r.added(first, "stranger")
	if err := stranger.setUp(fill.Options{}, "FOMO_IDENTITY=agent-two"); err == nil {
		t.Error("an identity the list lacks was filled")
	}
}

// Claim: a stale checkout, a key that is not the listed one and one file that cannot be opened each write nothing, and
// leave no readable value in the checkout or the temporary folder.
func TestWhatCannotBeFilledWholeWritesNothing(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	c := r.added(first, "pc")
	temp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	nothing := func(why string) {
		t.Helper()
		before := tree(t, c.home)
		if err := c.setUp(fill.Options{}); err == nil {
			t.Error(why + ": not refused")
		}
		after := tree(t, c.home)
		// The sops download itself is no part of the computer's files.
		maps.DeleteFunc(after, func(file, _ string) bool { return strings.Contains(file, "programs") })
		maps.DeleteFunc(before, func(file, _ string) bool { return strings.Contains(file, "programs") })
		if !maps.Equal(before, after) {
			t.Error(why+": files were written:", slices.Collect(maps.Keys(after)))
		}
		noValueIn(t, r.root)
		noValueIn(t, temp)
		if strings.Contains(c.out.String(), mark) {
			t.Error(why + ": a value was shown")
		}
	}

	r.behind = 2
	nothing("a stale checkout")
	r.behind = 0

	// The last file that is opened: everything before it was opened already.
	words := filepath.Join(r.root, "secrets", "private-words.txt")
	whole := read(t, words)
	write(t, words, strings.Replace(whole, "data:", "data:AAAA", 1))
	nothing("a file that cannot be opened")
	write(t, words, whole)

	d := c.deps()
	key := filepath.Join(d.Box.Credentials(d.Where), fill.AgeKeyFile)
	listed := read(t, key)
	other, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	write(t, key, other.String()+"\n")
	nothing("another key than the listed one")
	write(t, key, listed)
	if err := c.setUp(fill.Options{}); err != nil {
		t.Fatal("with all three put right:", err)
	}
}

// Claim: a value that differs and a name the repository does not hold stay and are named; --take replaces the one named
// alone; import leaves a differing value of the repository unless told.
func TestWhatDiffersOrIsOnlyHereStaysAndIsNamed(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	c := r.added(first, "pc")
	if err := c.setUp(fill.Options{}); err != nil {
		t.Fatal(err)
	}
	file := c.path("secrets", "secrets.env")
	mine := "# mine\nSHARED_TOKEN=" + mark + "-local\nQUOTED=" + mark + "-other\nLOCAL_ONLY=" + mark + "-x\n"
	write(t, file, mine)
	write(t, c.path("keys", "one.pem"), mark+"-local-key\n")
	if err := c.setUp(fill.Options{}); err != nil {
		t.Fatal(err)
	}
	if read(t, file) != mine || read(t, c.path("keys", "one.pem")) != mark+"-local-key\n" {
		t.Error("a differing value was changed")
	}
	for _, name := range []string{"secrets.env SHARED_TOKEN", "secrets.env QUOTED", "keys/one.pem", "secrets.env LOCAL_ONLY", "keys/target-account"} {
		if name != "keys/target-account" && !strings.Contains(c.out.String(), name) {
			t.Error("not named: " + name + "\n" + c.out.String())
		}
	}
	if strings.Contains(c.out.String(), mark) {
		t.Error("a value was shown")
	}

	if err := c.setUp(fill.Options{Take: []string{"SHARED_TOKEN"}}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(mine, mark+"-local\n", mark+"-shared\n", 1)
	if read(t, file) != want {
		t.Error("--take did not replace that one line alone")
	}

	// The same name differing in two files: the bare name is refused, as is one that names nothing; the printed
	// file and name picks one.
	own := c.path("secrets", "secrets.agent-one.env")
	write(t, own, "ONE_TOKEN="+mark+"-changed\nSHARED_TOKEN="+mark+"-mine\n")
	if err := c.imports(fill.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	write(t, own, "ONE_TOKEN="+mark+"-changed\nSHARED_TOKEN="+mark+"-again\n")
	write(t, file, strings.Replace(want, mark+"-shared\n", mark+"-local\n", 1))
	here, there := tree(t, c.path("secrets")), tree(t, r.root)
	for _, take := range [][]string{{"SHARED_TOKEN"}, {"NO_SUCH_NAME"}, {"secrets.env SHARED_TOKEN", "ONE_TOKEN_"}} {
		if err := c.setUp(fill.Options{Take: take}); err == nil {
			t.Error("--take was accepted:", take)
		}
		if err := c.imports(fill.ImportOptions{Replace: take}); err == nil {
			t.Error("--replace was accepted:", take)
		}
	}
	if !maps.Equal(here, tree(t, c.path("secrets"))) || !maps.Equal(there, tree(t, r.root)) {
		t.Error("a refused choice wrote")
	}
	if err := c.setUp(fill.Options{Take: []string{"secrets.env SHARED_TOKEN"}}); err != nil {
		t.Fatal(err)
	}
	if read(t, file) != want || !strings.Contains(read(t, own), mark+"-again") {
		t.Error("the printed label did not pick its one file")
	}

	sealed := filepath.Join(r.root, "secrets", "identities", "shared.env")
	before := read(t, sealed)
	c.out.Reset()
	if err := c.imports(fill.ImportOptions{}); err != nil {
		t.Fatal(err, c.out.String())
	}
	added := read(t, sealed)
	line := func(text, name string) string {
		for _, l := range strings.Split(text, "\n") {
			if strings.HasPrefix(l, name+"=") {
				return l
			}
		}
		return ""
	}
	if line(added, "LOCAL_ONLY") == "" || line(added, "QUOTED") != line(before, "QUOTED") || !strings.Contains(c.out.String(), "shared.env QUOTED") {
		t.Error("import: a new name is added, a differing one is left and named\n" + c.out.String())
	}
	if err := c.imports(fill.ImportOptions{Replace: []string{"secrets/identities/shared.env QUOTED"}}); err != nil {
		t.Fatal(err)
	}
	replaced := read(t, sealed)
	if line(replaced, "QUOTED") == line(added, "QUOTED") || line(replaced, "SHARED_TOKEN") != line(added, "SHARED_TOKEN") {
		t.Error("--replace must change its own line and no other")
	}
	noValueIn(t, r.root)
}

// Claim: nothing new reaches the readable settings/ unless --plain names it, an absolute path of either system never
// does, and an identity's file the rights list does not name is named.
func TestOnlyWhatIsNamedAsNoSecretReachesTheReadableSettings(t *testing.T) {
	r := newRepository(t)
	c := r.listed("mac")
	file := c.path("secrets", "settings.env")
	write(t, file, read(t, file)+"TYPED_HERE="+mark+"-token\nREGION_TWO=example-2\nUNIX_PATH=/opt/tool\nWINDOWS_PATH=C:\\tool\nHOME_PATH=~/tool\n")
	write(t, c.path("secrets", "settings.agent-one.env"), read(t, c.path("secrets", "settings.agent-one.env"))+"TYPED_HERE="+mark+"-other\n")
	write(t, c.path("secrets", "secrets.agent-two.env"), "TWO_TOKEN="+mark+"-two\n")
	if err := c.imports(fill.ImportOptions{}); err != nil {
		t.Fatal(err)
	}
	noValueIn(t, r.root)
	plain := filepath.Join(r.root, "settings", "shared.env")
	if got := read(t, plain); strings.Contains(got, "REGION_TWO") || strings.Contains(got, "HOME_PATH") {
		t.Error("a new name reached settings/ unasked:", got)
	}
	for _, say := range []string{"held back", "settings/shared.env TYPED_HERE", "settings/shared.env REGION_TWO", "settings.env UNIX_PATH", "settings.env WINDOWS_PATH", "secrets.agent-two.env"} {
		if !strings.Contains(c.out.String(), say) {
			t.Error("not named: " + say + "\n" + c.out.String())
		}
	}
	if status := c.status(); !strings.Contains(status, "secrets.agent-two.env") {
		t.Error("status:", status)
	}
	if err := c.imports(fill.ImportOptions{Plain: []string{"TYPED_HERE"}}); err == nil {
		t.Error("a bare name held back in two files was written")
	}
	if err := c.imports(fill.ImportOptions{Plain: []string{"REGION_TWO", "settings/shared.env HOME_PATH"}}); err != nil {
		t.Fatal(err)
	}
	got := read(t, plain)
	if !strings.Contains(got, "REGION_TWO=example-2\n") || !strings.Contains(got, "HOME_PATH=~/tool\n") || strings.Contains(got, "PATH=/") || strings.Contains(got, `C:\`) {
		t.Error("settings/:", got)
	}
	noValueIn(t, r.root)
}

// Claim: two different files of one key name are never made one: the import names both settings and writes nothing, and
// so it does when a setting would name a key the repository holds otherwise.
func TestTwoDifferentKeysOfOneNameAreRefused(t *testing.T) {
	r := newRepository(t)
	c := r.listed("mac")
	other := filepath.Join(c.home, "other", "one.pem")
	write(t, other, mark+"-eva-own\n")
	file := c.path("secrets", "settings.agent-eva.env")
	write(t, file, "EVA_KEY_FILE="+other+"\n")
	refused := func(why string, say ...string) {
		t.Helper()
		before := tree(t, r.root)
		err := c.imports(fill.ImportOptions{Plain: []string{"all"}})
		if err == nil || strings.Contains(err.Error(), mark) {
			t.Fatal(why+":", err)
		}
		for _, s := range say {
			if !strings.Contains(err.Error(), s) {
				t.Error(why+": not named: "+s+":", err)
			}
		}
		if !maps.Equal(before, tree(t, r.root)) {
			t.Error(why + ": the repository was written")
		}
	}
	refused("two settings, two files", "settings.agent-one.env APP_KEY_FILE", "settings.agent-eva.env EVA_KEY_FILE")
	// The same, on a computer that has only the second file: the repository holds another key of that name.
	if err := os.Remove(c.path("keys", "one.pem")); err != nil {
		t.Fatal(err)
	}
	write(t, c.path("secrets", "settings.agent-one.env"), "")
	refused("a key the repository holds otherwise", "one.pem", "settings.agent-eva.env EVA_KEY_FILE")
	write(t, file, "")
	if err := os.Remove(c.path("denylist")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(c.path("denylist"), "words"), "x\n")
	refused("a folder in place of the word list", "denylist is a folder, and a file of words is expected")
}

// Claim: two computers with the same copies get Monitor files with the same projects and daily limits, which `monitor
// check` takes; a second set-up keeps this computer's paths and its own keys, takes a project added to the list, names
// one with no copy, and keeps and names a limit that differs or that the list lacks.
func TestTwoComputersListTheSameProjectsAndLimits(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	write(t, filepath.Join(r.root, "settings", "monitor.toml"), projects)
	pc := r.added(first, "pc")
	copyOf := func(c *computer, name string) string {
		dir := filepath.Join(c.home, "code", name)
		write(t, filepath.Join(dir, "factory.toml"), "[plan]\nworktrees = \"../trees\"\nbase = \"main\"\n")
		return dir
	}
	load := func(c *computer) settings.Settings {
		t.Helper()
		s, err := settings.Load(c.config("monitor", "monitor.toml"), settings.Env{Environ: c.env, Home: c.home})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	var shown []string
	for _, c := range []*computer{first, pc} {
		// The first has its file already, with no daily limits and a setting of its own.
		if c == first {
			write(t, c.config("monitor", "monitor.toml"), "login_folder = \"\"\n[[project]]\nname = \"one\"\nrepository = \"acme/one\"\ncheckout = \""+filepath.ToSlash(copyOf(c, "one"))+"\"\nlanding = false\nidentity = \"agent-one\"\n")
		}
		checkouts := map[string]string{"two": copyOf(c, "two")}
		if c == pc {
			checkouts["one"] = copyOf(c, "one")
		}
		if err := c.setUp(fill.Options{Checkouts: checkouts}); err != nil {
			t.Fatal(err, c.out.String())
		}
		s := load(c)
		line := s.Droplet
		if s.DailyLimits == nil {
			t.Fatal("no daily limits")
		}
		line += " " + strings.Join([]string{s.Projects[0].Name, s.Projects[1].Name}, ",")
		if s.DailyLimits.Spend != 5 || s.DailyLimits.Model != 3 || len(s.Projects) != 2 {
			t.Errorf("%s: %+v %+v", c.name, s.DailyLimits, s.Projects)
		}
		shown = append(shown, line)
	}
	if shown[0] != shown[1] {
		t.Error("the two differ:", shown)
	}
	if s := load(first); s.LoginFolder != "" || s.Default.LoginFolder {
		t.Error("the computer's own setting was dropped")
	}

	// `monitor check` reads the box file the pointer names, from this process's folders.
	for _, kv := range pc.env {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	var errs strings.Builder
	if n := check.Run(io.Discard, &errs, pc.config("monitor", "monitor.toml"), settings.Env{Environ: pc.env, Home: pc.home}); n > 0 {
		t.Error("monitor check:", errs.String())
	}

	// The list moves on, and this computer's file has a limit of its own.
	write(t, filepath.Join(r.root, "settings", "monitor.toml"), strings.Replace(projects, "model_usd = 3\n", "", 1)+"\n[[project]]\nname = \"three\"\nrepository = \"acme/three\"\nlanding = false\n")
	file := pc.config("monitor", "monitor.toml")
	write(t, file, strings.Replace(read(t, file), "spend_usd = 5.0", "spend_usd = 9.0", 1))
	if err := pc.setUp(fill.Options{}); err != nil {
		t.Fatal(err, pc.out.String())
	}
	s := load(pc)
	if s.DailyLimits.Spend != 9 || s.DailyLimits.Model != 3 || len(s.Projects) != 2 || s.Projects[0].Checkout != filepath.ToSlash(filepath.Join(pc.home, "code", "two")) && s.Projects[1].Checkout != filepath.ToSlash(filepath.Join(pc.home, "code", "two")) {
		t.Errorf("after the list changed: %+v %+v", s.DailyLimits, s.Projects)
	}
	for _, say := range []string{"monitor.toml daily_limits spend_usd", "monitor.toml daily_limits model_usd", "three"} {
		if !strings.Contains(pc.out.String(), say) {
			t.Error("not named: " + say + "\n" + pc.out.String())
		}
	}
	if err := pc.setUp(fill.Options{Checkouts: map[string]string{"three": copyOf(pc, "three")}}); err != nil || len(load(pc).Projects) != 3 {
		t.Error("a project added to the list:", err, pc.out.String())
	}
}

// Claim: remove says first to delete the Tailscale device, then that the shared passwords still hold; the computer drops
// out of the list and of every file's readers, and every key it may hold is named. Set changes its own line alone.
func TestRemoveTakesTheComputerOutOfEveryFileAndNamesTheKeys(t *testing.T) {
	r := newRepository(t)
	first := r.listed("mac")
	gone := r.added(first, "pc")
	if err := gone.setUp(fill.Options{}); err != nil {
		t.Fatal(err)
	}
	first.out.Reset()
	if err := fill.Remove(context.Background(), first.deps(), "pc"); err != nil {
		t.Fatal(err, first.out.String())
	}
	lines := strings.Split(first.out.String(), "\n")
	if !strings.HasPrefix(lines[2], "acting as the owner") {
		t.Error("who:", lines[:3])
	}
	if !strings.Contains(lines[0], "Tailscale") || !strings.Contains(lines[1], "shared passwords") {
		t.Error("the first lines:", lines[:2])
	}
	for _, name := range []string{"shared SHARED_TOKEN", "agent-one ONE_TOKEN", "agent-eva EVA_TOKEN", "keys/one.pem", "keys/pages-key", "keys/efiongs-fomo-ci-deploy"} {
		if !strings.Contains(first.out.String(), name) {
			t.Error("not named: " + name)
		}
	}
	list, _, err := computers.Read(filepath.Join(r.root, computers.FileName))
	if err != nil || len(list) != 1 || list[0].Name != "mac" {
		t.Fatal(list, err)
	}
	if err := fill.Set(context.Background(), first.deps(), fill.Target{File: "secrets/identities/shared.env", Name: "SHARED_TOKEN"}, func() ([]byte, error) { return []byte(mark + "-new\n"), nil }); err != nil {
		t.Fatal("the one that stays can still write:", err)
	}
	// The removed one, with its key, opens nothing.
	if err := os.RemoveAll(gone.path("secrets")); err != nil {
		t.Fatal(err)
	}
	d := gone.deps()
	key := filepath.Join(d.Box.Credentials(d.Where), fill.AgeKeyFile)
	write(t, filepath.Join(r.root, computers.FileName), strings.Replace(read(t, filepath.Join(r.root, computers.FileName)), list[0].Age, agePublic(t, gone), 1))
	if err := gone.setUp(fill.Options{}); err == nil {
		t.Error("the removed computer opened a file with " + key)
	}
	noValueIn(t, r.root)
}

func agePublic(t *testing.T, c *computer) string {
	t.Helper()
	public, err := c.deps().AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	return public
}

// Claim: a computer's own old needs-you is replaced by the pinned release's, a running one too, and a computer with none
// gets none; a download that fails leaves the old one as it was.
func TestAnOldNeedsYouCopyIsReplaced(t *testing.T) {
	r := newRepository(t)
	name := "needs-you"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	pinned := []byte("the pinned release")
	sum := sha(pinned)
	key, ok := launcher.PlatformKey(runtime.GOOS, runtime.GOARCH)
	if !ok {
		t.Skip("the suite is not built for this system")
	}
	write(t, filepath.Join(r.root, filepath.FromSlash(launcher.PinFile)),
		`{"suite":"v0.1","tools":{"needs-you":{"version":"1.0.0","files":{"`+key+`":{"name":"needs-you-pinned","sha256":"`+sum+`"}}}}}`)

	none := r.computer("none")
	none.fetch["needs-you-pinned"] = pinned
	if err := none.setUp(fill.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(none.home, ".local", "bin", name)); err == nil {
		t.Error("a copy was added where there was none")
	}

	c := r.computer("pc")
	copy := filepath.Join(c.home, ".local", "bin", name)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	write(t, copy, read(t, self))
	if err := os.Chmod(copy, 0o755); err != nil {
		t.Fatal(err)
	}
	running := exec.Command(copy, "-test.run=^TestHoldsTheCopyOpen$")
	running.Env = append(os.Environ(), "FOMO_TEST_HOLD=1")
	in, err := running.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := running.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); running.Wait() })
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}

	if err := c.setUp(fill.Options{}); err == nil {
		t.Error("a download that failed went unsaid")
	}
	if read(t, copy) != read(t, self) {
		t.Error("the old copy was touched before the new one was there")
	}
	c.fetch["needs-you-pinned"] = pinned
	if err := c.setUp(fill.Options{}); err != nil {
		t.Fatal(err, c.out.String())
	}
	if read(t, copy) != string(pinned) || !strings.Contains(c.out.String(), "replaced") {
		t.Error("the running copy was not replaced: " + c.out.String())
	}
}

// TestHoldsTheCopyOpen is the old copy while it runs: it says it is up and waits for its input to close.
func TestHoldsTheCopyOpen(t *testing.T) {
	if os.Getenv("FOMO_TEST_HOLD") == "" {
		t.Skip("only as the running copy of another test")
	}
	os.Stdout.WriteString("up\n")
	done := make(chan struct{})
	go func() { io.Copy(io.Discard, os.Stdin); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Minute):
	}
}
