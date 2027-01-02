package setup_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"github.com/efi0ng/efiongs-fomo/internal/needsyou"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const (
	sudoers    = "/etc/sudoers.d/efiongs-fomo-ci"
	jobConfig  = "/srv/factory/.config/efiongs-fomo-ci/job-runner.toml"
	daemonFile = "/etc/landing/daemons/factory.toml"
	startPath  = "/srv/factory/bin/landing"
	landing    = "/usr/local/bin/landing"
	review     = "/usr/local/bin/review"
	natsBin    = "/usr/local/bin/nats-server"
	poolBin    = "/usr/local/bin/pod-pool"
	poolFile   = "/etc/pod-pool/pod-pool.toml"
	storeFile  = "/etc/pod-pool/cistore.toml"
)

var putBack = []string{sudoers, jobConfig, daemonFile, startPath, landing, review, poolFile}

// A program whose sha-256 is not the pin's is never installed: not a pinned program, not the nats-server archive, and the one in place stays.
func TestAProgramWhoseSha256IsWrongIsNeverInstalled(t *testing.T) {
	right := []byte("the pinned landing")
	sum := func(b []byte) string { return setupSum(b) }
	pinned := setup.Pinned{
		Source:   launcher.Source{Releases: "https://example.test/r", Fetch: func(string) ([]byte, error) { return []byte("another program"), nil }},
		Manifest: &manifest.Manifest{Suite: "v1", Tools: map[string]manifest.Tool{"landing": {Files: map[string]manifest.File{"linux-amd64": {Name: "landing-linux-amd64", SHA256: sum(right)}}}}},
		Cache:    t.TempDir(),
	}
	if _, err := pinned.Program("landing"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a download with the wrong sha-256 gave %v", err)
	}
	if kept, _ := filepath.Glob(filepath.Join(pinned.Cache, "*", "*")); len(kept) != 0 {
		t.Errorf("the cache keeps %v", kept)
	}

	w := centralUp(t)
	w.host.Files[natsBin] = &settest.File{Data: []byte("old nats")}
	w.fetch.Archive = []byte("not the pinned archive")
	if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), "not the pinned") {
		t.Fatalf("a wrong nats-server archive gave %v", err)
	}
	if got := w.host.Text(natsBin); got != "old nats" {
		t.Errorf("nats-server is now %q", got)
	}
}

// A sudo rule that visudo refuses never replaces the one there: the daemon's user neither loses nor gains a right.
func TestASudoRuleThatVisudoRefusesNeverReplacesTheOneThere(t *testing.T) {
	for _, there := range []bool{true, false} {
		w := centralUp(t)
		if there {
			w.host.Files[sudoers] = &settest.File{Data: []byte("# the old rule\n"), Mode: 0o440}
		}
		w.host.Answer = func(argv []string) (int, string, bool) { return 1, "syntax error", argv[0] == "visudo" }
		err := w.run(setup.Options{})
		if err == nil || !strings.Contains(err.Error(), "visudo") {
			t.Fatalf("there=%v: the refusal gave %v", there, err)
		}
		if got := w.host.Text(sudoers); (there && got != "# the old rule\n") || (!there && got != "") {
			t.Errorf("there=%v: the rule is now %q", there, got)
		}
		if _, left := w.host.Files[sudoers+".staged"]; left {
			t.Errorf("there=%v: the staged file is left", there)
		}
		for _, c := range w.host.Commands() {
			if strings.HasPrefix(c, "mv ") {
				t.Errorf("there=%v: %q ran", there, c)
			}
		}
	}
}

// The sudo rule lets the daemon's user start the one provisioning service as root and, on a product box, start the
// self-update and run the scope command as the scope user, and nothing else. A central Droplet's rule is the first alone.
func TestTheSudoRuleHasOnlyWhatTheDaemonUserMayDo(t *testing.T) {
	rules := func(w *world) []string {
		var got []string
		for _, line := range strings.Split(w.host.Text(sudoers), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				got = append(got, line)
			}
		}
		return got
	}
	const provision = "factory ALL=(root) NOPASSWD: /usr/bin/systemctl start factory-provision.service"
	product := productBoxWorld(t)
	if err := setup.RunProduct(product.box, product.host, product.fetch, setup.Options{}); err != nil {
		t.Fatal(err, product.host.Said())
	}
	want := []string{provision, "factory ALL=(root) NOPASSWD: /usr/bin/systemctl start --no-block factory-update.service", "factory ALL=(scope) NOPASSWD: /usr/bin/scope --json *"}
	if got := rules(product); !slices.Equal(got, want) {
		t.Errorf("a product box's rules %q, want %q", got, want)
	}
	central := centralUp(t)
	if err := central.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := rules(central); !slices.Equal(got, []string{provision}) {
		t.Errorf("a central Droplet's rules %q", got)
	}
}

// Whatever step fails, the files of the put-back list are as they were, with their owner and mode: on a box in use, and on an empty one, where a file
// that was absent is removed. A step that fails and is only said (the swap) does not stop the set-up.
func TestAFailureAtEachStageLeavesTheFilesOfThePutBackAsTheyWere(t *testing.T) {
	prepare := func(built bool) *world {
		if !built {
			return centralNew(t)
		}
		w := centralUp(t)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		// What a later release or box file makes other than it is: each put-back file is rewritten.
		w.host.Files[daemonFile] = &settest.File{Data: []byte("# the daemon's file\n"), Owner: "factory", Group: "factory", Mode: 0o640}
		w.host.Files[poolFile].Owner, w.host.Files[poolFile].Group, w.host.Files[poolFile].Mode = "factory", "factory", 0o640
		w.host.Files[sudoers] = &settest.File{Data: []byte("# the old rule\n"), Owner: "root", Group: "root", Mode: 0o440}
		w.host.Files[jobConfig].Data = []byte("# the old jobs\n")
		w.box.Central.Pods.MaxPods++
		for name := range w.fetch.Programs {
			w.fetch.Programs[name] = []byte(name + " v2")
		}
		w.host.Events = nil
		return w
	}
	for _, built := range []bool{true, false} {
		counting := prepare(built)
		counting.host.Counting = true
		if err := counting.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		stages, exercised := counting.host.Counted, 0
		for k := 1; k <= stages; k++ {
			w := prepare(built)
			before := w.host.Snapshot(putBack...)
			w.host.Counting, w.host.FailAt = true, k
			err := w.run(setup.Options{})
			if err == nil {
				continue
			}
			if after := w.host.Snapshot(putBack...); after != before {
				t.Fatalf("built=%v, effect %d failed: the put-back files are now\n%s\nwere\n%s", built, k, after, before)
			}
			if wrote := strings.Join(w.host.Writes(), " "); strings.Contains(wrote, landing) || strings.Contains(wrote, sudoers+".staged") {
				exercised++
			}
		}
		if exercised < 5 {
			t.Errorf("built=%v: only %d of %d failures came after a put-back file was changed", built, exercised, stages)
		}
	}
}

// A file of the put-back list that is there and cannot be read fails the set-up before anything is changed: a put-back would delete it as absent.
func TestAFileOfThePutBackThatCannotBeReadFailsTheSetUp(t *testing.T) {
	for _, path := range putBack {
		w := centralUp(t)
		w.host.Files[path] = &settest.File{Data: []byte("x")}
		w.host.ReadFails[path] = errors.New("permission denied")
		if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: the set-up gave %v", path, err)
		}
		for _, e := range w.host.Events {
			if e.Kind == "write" && e.Path != "" {
				t.Errorf("%s: wrote %s", path, e.Path)
			}
		}
	}
}

// Each service runs as its own user, never root: only the one-shot provisioning service, which is root's, names none.
func TestEachServiceRunsAsItsOwnUserNeverRoot(t *testing.T) {
	w := centralUp(t)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	users := map[string]string{"factory-nats": "nats", "factory-pool": "factory", "factory-cistore": "factory", "factory-jobs": "factory", "factory-needs-you": "factory", "factory-daemon": "factory"}
	for service, user := range users {
		text := w.host.Text("/etc/systemd/system/" + service + ".service")
		if !regexp.MustCompile(`(?m)^User=`+user+`$`).MatchString(text) || strings.Contains(text, "User=root") {
			t.Errorf("%s runs as %q in\n%s", service, user, text)
		}
	}
	if text := w.host.Text("/etc/systemd/system/factory-provision.service"); text == "" || strings.Contains(text, "User=") {
		t.Errorf("the provisioning service names a user:\n%s", text)
	}
}

// Every settings file the set-up writes is accepted by the reader of the program that gets it. A central Droplet's job service runs the review desk alone; a
// product's test kinds are its product box's, whose file TestAProductBoxSetUpMakesItsJobsAndNoServiceOfTheCentralDroplets loads.
func TestEachSettingsFileWrittenIsAcceptedByItsProgramsOwnReader(t *testing.T) {
	w := centralUp(t)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keep := func(path string) string {
		name := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(name, []byte(w.host.Text(path)), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	if cfg, err := jobs.LoadConfig(keep(jobConfig)); err != nil {
		t.Errorf("the job service refuses its file: %v\n%s", err, w.host.Text(jobConfig))
	} else if len(cfg.Kinds) != 1 || cfg.Kinds["review"].Command[1] != "answer" {
		t.Errorf("the job kinds are %+v", cfg.Kinds)
	}
	if _, err := needsyou.LoadConfig(keep("/srv/factory/.config/efiongs-fomo-ci/needs-you.toml")); err != nil {
		t.Errorf("the needs-you service refuses its file: %v", err)
	}
	if _, err := pool.LoadConfig(keep(poolFile)); err != nil {
		t.Errorf("the pool refuses its file: %v", err)
	}
}

// On a box in use the log store's file keeps the box's own tables: only the key names change.
func TestOnABoxInUseTheStoreFileKeepsItsOwnTables(t *testing.T) {
	// A central Droplet's store file takes the Factory's key names and keeps its own tables.
	const keys = "[keys]\nendpoint = \"CI_STORE_ENDPOINT\"\nbucket = \"CI_STORE_BUCKET\"\nkey_id = \"CI_STORE_WRITE_KEY_ID\"\nsecret = \"CI_STORE_WRITE_SECRET\"\n"
	const own = "[broker]\nurl = \"nats://100.64.0.9:4222\"\ndriver_credentials = \"/etc/pod-pool/driver.json\"\n\n[serve]\nkinds = [\"runs\"]\n"
	const secrets = "APP_CLIENT_ID=id-1\nCI_STORE_ENDPOINT=e\nCI_STORE_BUCKET=b\nCI_STORE_WRITE_KEY_ID=i\n"
	inUse := func(secrets string) *world {
		w := centralUp(t)
		w.host.Files[storeFile] = &settest.File{Data: []byte(boxStore), Owner: "factory", Group: "factory", Mode: 0o644}
		w.host.Files["/srv/factory/secrets.env"].Data = []byte(secrets)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := inUse(secrets + "CI_STORE_WRITE_SECRET=k\n")
	if got, want := w.host.Text(storeFile), keys+"\n"+own; got != want {
		t.Errorf("the store file is\n%s\nwant\n%s", got, want)
	}
	if f := w.host.Files[storeFile]; f.Owner != "factory" || f.Mode != 0o644 {
		t.Errorf("the store file is %s:%s %o", f.Owner, f.Group, f.Mode)
	}

	// With a key name the secrets file lacks, the store file stays and the names missing are said.
	w = inUse(secrets)
	if got := w.host.Text(storeFile); got != boxStore {
		t.Errorf("the store file changed to\n%s", got)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "lacks CI_STORE_WRITE_SECRET") || strings.Contains(said, "=k") {
		t.Errorf("said %q", said)
	}
}

// A central Droplet's pool file that the pool cannot read, or that has no broker address and agent key to keep, is said and left as it is, and the set-up
// goes on.
func TestAPoolFileACentralSetUpCannotReadIsSaidAndKept(t *testing.T) {
	for name, change := range map[string]func(string) string{
		"not TOML":       func(filled string) string { return filled + "max_pods = [\n" },
		"an unknown key": func(filled string) string { return "stray = 1\n" + filled },
		"no agent key kept": func(filled string) string {
			return regexp.MustCompile(`(?m)^public_keys = .*\n`).ReplaceAllString(filled, "")
		},
	} {
		w := centralUp(t)
		broken := change(w.host.Text(poolFile))
		w.host.Files[poolFile].Data = []byte(broken)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(name, err)
		}
		if got := w.host.Text(poolFile); got != broken {
			t.Errorf("%s: the pool file changed to\n%s", name, got)
		}
		if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "the pool settings were not updated") {
			t.Errorf("%s: said %q", name, said)
		}
	}
}

// Run twice on the same built host, the second run writes nothing and restarts nothing; a change restarts only the service whose program, file or unit it is.
func TestOnlyAServiceWhoseFileOrProgramChangedRestarts(t *testing.T) {
	w := centralUp(t)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	first := w.host.Commands()
	if len(w.host.Writes()) == 0 || !contains(first, "systemctl daemon-reload") {
		t.Fatalf("the first run wrote %v", w.host.Writes())
	}
	restarted := func() []string {
		var got []string
		for _, c := range w.host.Commands() {
			if strings.HasPrefix(c, "systemctl try-restart") || c == "systemctl daemon-reload" {
				got = append(got, strings.TrimPrefix(c, "systemctl try-restart --no-block "))
			}
		}
		return got
	}
	w.host.Events = nil
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := w.host.Writes(); len(got) != 0 {
		t.Errorf("the second run wrote %v", got)
	}
	if got := restarted(); len(got) != 0 {
		t.Errorf("the second run restarted %v", got)
	}

	w.host.Events = nil
	w.fetch.Programs["cistore"] = []byte("cistore v2")
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := restarted(); strings.Join(got, ",") != "factory-cistore" {
		t.Errorf("a new cistore restarted %v", got)
	}

	w.host.Events = nil
	w.host.Files[poolFile].Data = []byte(strings.Replace(w.host.Text(poolFile), "max_pods = 6", "max_pods = 5", 1))
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := restarted(); strings.Join(got, ",") != "factory-pool" {
		t.Errorf("new pool limits restarted %v", got)
	}
	if got := w.host.Writes(); strings.Join(got, ",") != poolFile {
		t.Errorf("wrote %v", got)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// nats-server is replaced only when the one there is another program, by comparing it and never running it; a program that cannot be had is said and the old one stays, except
// the pool, landing and review, whose lack fails the set-up.
func TestProgramsAreReplacedOnlyWhenTheyDifferAndTheOnesThatMustBeThereFailTheSetUp(t *testing.T) {
	w := centralUp(t)
	_, _, program := pinFor(t)
	w.host.Files[natsBin] = &settest.File{Data: program}
	w.host.Files["/usr/local/bin/cistore"] = &settest.File{Data: []byte("old cistore")}
	w.fetch.Fails["cistore"] = errors.New("no pin yet")
	w.fetch.Fails["needs-you"] = errors.New("no pin yet")
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if contains(w.host.Writes(), natsBin) {
		t.Error("the pinned nats-server was replaced by itself")
	}
	for _, c := range w.host.Commands() {
		if strings.HasPrefix(c, natsBin) {
			t.Errorf("ran %q", c)
		}
	}
	if got := w.host.Text("/usr/local/bin/cistore"); got != "old cistore" {
		t.Errorf("cistore is %q", got)
	}
	said := strings.Join(w.host.Said(), "\n")
	for _, want := range []string{"the pinned cistore was not installed (no pin yet); serve keeps the old one", "the pinned needs-you was not installed (no pin yet); the needs-you service does not run"} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q in %q", want, said)
		}
	}

	for _, name := range []string{"landing", "review", "pod-pool"} {
		w := centralNew(t)
		w.fetch.Fails[name] = errors.New("no pin yet")
		if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: the set-up gave %v", name, err)
		}
	}
	w = centralNew(t)
	w.fetch.Fails["landing"] = errors.New("no pin yet")
	_ = w.run(setup.Options{})
	if w.host.Slept != 2 || len(w.fetch.Asked) != 3 {
		t.Errorf("landing was tried %d times with %d waits", len(w.fetch.Asked), w.host.Slept)
	}
}

// A trial's landing daemon is never enabled, its pool records nothing, and it keeps its own short limits.
func TestATrialsDaemonIsNeverEnabledAndItKeepsItsLimits(t *testing.T) {
	w := centralUp(t)
	// A trial's short limits, which a live box's set-up would replace with the box file's.
	short := strings.Replace(w.host.Text(poolFile), "max_pods = 6", "max_pods = 1", 1)
	w.host.Files[poolFile].Data = []byte(short)
	if err := w.run(setup.Options{Trial: true}); err != nil {
		t.Fatal(err)
	}
	enabled := ""
	for _, c := range w.host.Commands() {
		if strings.HasPrefix(c, "systemctl enable") {
			enabled = c
		}
	}
	if strings.Contains(enabled, "factory-daemon") || !strings.Contains(enabled, "factory-pool") {
		t.Errorf("enabled: %q", enabled)
	}
	if got := w.host.Text(poolFile); got != short {
		t.Errorf("a trial's pool file changed to\n%s", got)
	}
	if text := w.host.Text("/etc/systemd/system/factory-pool.service"); strings.Contains(text, "POD_POOL_RECORDS") {
		t.Errorf("a trial's pool records its pods:\n%s", text)
	}
	if text := w.host.Text("/etc/systemd/system/factory-provision.service"); !strings.Contains(text, "--trial") {
		t.Errorf("the provisioning service does not say trial:\n%s", text)
	}
}

// The set-up runs with an environment that has no HOME, as a service gives it: the cache is root's, and the service file it writes sets a HOME for the launcher.
func TestTheSetUpRunsWithNoHomeAndItsServiceFileSetsOne(t *testing.T) {
	none := func(string) string { return "" }
	if got, err := setup.CacheRoot(none); err != nil || got != "/root/.cache/efiongs-fomo/suites" {
		t.Errorf("with no HOME the cache is %q, %v", got, err)
	}
	env := map[string]string{"AFT_CACHE": "/var/cache/x"}
	if got, _ := setup.CacheRoot(func(k string) string { return env[k] }); got != "/var/cache/x" {
		t.Errorf("AFT_CACHE gives %q", got)
	}
	w := centralUp(t)
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if text := w.host.Text("/etc/systemd/system/factory-provision.service"); !strings.Contains(text, "\nEnvironment=HOME=/root\n") ||
		!strings.Contains(text, "ExecStart=/srv/factory/app/.fomo-bin/fomo ci-box provision\n") {
		t.Errorf("the provisioning service is\n%s", text)
	}
}

// The swap file is said and never fatal: a failed step is one said line, and a box already swapping only gets its fstab line, once.
func TestTheSwapFileIsSaidAndNeverFatal(t *testing.T) {
	w := centralUp(t)
	w.host.Answer = func(argv []string) (int, string, bool) { return 1, "no space", argv[0] == "fallocate" }
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(w.host.Said(), "\n"); !strings.Contains(said, "swap was not set up (fallocate failed (1): no space); the next run tries again") {
		t.Errorf("said %q", said)
	}
	if w.host.Text("/etc/fstab") != "" {
		t.Error("fstab changed")
	}

	w = centralUp(t)
	w.host.Files["/etc/fstab"] = &settest.File{Data: []byte("UUID=1 / ext4 defaults 0 1")}
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 0, "/swapfile\n", strings.Join(argv, " ") == "swapon --show=NAME --noheadings"
	}
	for i := 0; i < 2; i++ {
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.host.Text("/etc/fstab"); got != "UUID=1 / ext4 defaults 0 1\n/swapfile none swap sw 0 0\n" {
		t.Errorf("fstab is %q", got)
	}
	for _, c := range w.host.Commands() {
		if strings.HasPrefix(c, "mkswap") || strings.HasPrefix(c, "fallocate") {
			t.Errorf("an active swap file was made again: %q", c)
		}
	}
}

// Users are added only when missing, with no login; files are handed over only when there, each with its mode. A central Droplet adds the broker's and
// the daemon's; the scope step's is a product box's.
func TestUsersAreAddedOnlyWhenMissingAndOnlyFilesThereAreHandedOver(t *testing.T) {
	w := centralNew(t)
	w.host.Users["factory"] = true
	w.host.Files["/srv/factory/secrets.env"] = &settest.File{}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	cmds := strings.Join(w.host.Commands(), "\n")
	for _, want := range []string{"useradd --system --home-dir /var/lib/nats --shell /usr/sbin/nologin nats", "chmod 0600 /srv/factory/secrets.env", "chmod 0711 /srv/factory"} {
		if !strings.Contains(cmds, want) {
			t.Errorf("did not run %q", want)
		}
	}
	if strings.Contains(cmds, "useradd --system --home-dir /srv/factory --shell /usr/sbin/nologin factory") || strings.Contains(cmds, "factory-scope") {
		t.Error("added a user that was there, or a scope user")
	}
	if strings.Contains(cmds, "chmod 0600 /srv/factory/github-app.pem") {
		t.Error("handed over a key file that is not there")
	}

	product := productBoxWorld(t)
	product.host.Users["factory"] = true
	if err := setup.RunProduct(product.box, product.host, product.fetch, setup.Options{}); err != nil {
		t.Fatal(err)
	}
	cmds = strings.Join(product.host.Commands(), "\n")
	if !strings.Contains(cmds, "useradd --system --home-dir /var/lib/factory-scope --shell /usr/sbin/nologin scope") ||
		strings.Contains(cmds, "useradd --system --home-dir /srv/factory --shell /usr/sbin/nologin factory\n") {
		t.Errorf("a product box's users:\n%s", cmds)
	}
}

// The files a set-up leaves unmentioned are never in its writes: it changes no file it does not know.
func TestTheSetUpWritesOnlyFilesItKnows(t *testing.T) {
	w := centralUp(t)
	const proof = "/etc/efiongs-fomo/deploy/acme/project.sha256"
	w.host.Files["/srv/factory/landing.json"] = &settest.File{Data: []byte("{}")}
	w.host.Files[proof] = &settest.File{Data: []byte("proof")}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if w.host.Text("/srv/factory/landing.json") != "{}" || w.host.Text(proof) != "proof" {
		t.Error("a file the set-up does not know changed")
	}
	for _, p := range w.host.Writes() {
		if !strings.HasPrefix(p, "/etc/") && !strings.HasPrefix(p, "/usr/local/bin/") && !strings.HasPrefix(p, "/srv/factory/") {
			t.Errorf("wrote %s", p)
		}
	}
}

// A failed set-up puts back a service file it changed with the owner and mode it had, not with default rights.
func TestAFailedSetUpRestoresAChangedServiceFileWithItsOwnerAndMode(t *testing.T) {
	w := centralUp(t)
	unit := "/etc/systemd/system/factory-provision.service"
	w.host.Files[unit] = &settest.File{Data: []byte("old unit"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 1, "injected enable failure", len(argv) > 1 && argv[0] == "systemctl" && argv[1] == "enable"
	}
	if err := w.run(setup.Options{}); err == nil || !strings.Contains(err.Error(), "injected enable failure") {
		t.Fatalf("the set-up gave %v", err)
	}
	if got := w.host.Files[unit]; got == nil || string(got.Data) != "old unit" || got.Owner != "ci" || got.Group != "ci" || got.Mode != 0o600 {
		t.Errorf("the unit is %+v, want its old bytes, owner and mode", got)
	}
}

// Root's password is locked, and what makes PAM call it expired is cleared, each only where it is so: DigitalOcean's
// "must be changed" mark (a last change on day 0) and its limit of 14600 days, which a password with no last change is past.
func TestRootsPasswordIsLockedAndNeverExpires(t *testing.T) {
	for status, want := range map[string]string{
		"root P 1970-01-01 0 14600 14 -1": "passwd -l root,chage -d -1 -M -1 root",
		"root L 1970-01-01 0 -1 14 -1":    "chage -d -1 -M -1 root",
		"root L never 0 14600 14 -1":      "chage -d -1 -M -1 root",
		"root P 2026-12-20 0 -1 7 -1":     "passwd -l root",
		"root L never 0 -1 14 -1":         "",
	} {
		w := centralUp(t)
		w.host.Answer = func(argv []string) (int, string, bool) {
			return 0, status + "\n", strings.Join(argv, " ") == "passwd -S root"
		}
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range w.host.Commands() {
			if strings.HasPrefix(c, "passwd -l") || strings.HasPrefix(c, "chage") {
				got = append(got, c)
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: ran %v, want %s", status, got, want)
		}
	}
}
