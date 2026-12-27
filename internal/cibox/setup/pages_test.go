package setup_test

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
)

const (
	pagesKey       = "/var/lib/pages/.ssh/pages_read"
	pagesCaddyfile = "/etc/factory-pages/Caddyfile"
	pagesUnit      = "/etc/systemd/system/factory-pages.service"
	pagesServed    = `{"Web": {"example.ts.net:443": {"Handlers": {"/": {"Proxy": "unix:/run/factory-pages/caddy.sock"}}}}}`
)

// withPages gives the box the pages' read key, a reader and the pages client's settings in the release.
func (w *world) withPages(reader string) {
	w.host.Files[pagesKey] = &settest.File{Data: []byte("key"), Owner: "pages", Group: "pages", Mode: 0o600}
	w.host.Files[settingsEnv] = &settest.File{Data: []byte("PAGES_READER=" + reader + "\n"), Owner: "factory", Group: "factory", Mode: 0o600}
	w.host.Files["/srv/factory/app/efiongs-fomo-pages.toml"] = &settest.File{Data: []byte("team = \"X\"\nrepository = \"https://github.com/acme/pages.git\"\nbase = \"https://example.ts.net\"\n")}
}

// The pages answer only the named reader, and nobody when the reader is missing or is not a login, or when the key is: a box that lost its key is made to
// refuse everyone, its route withdrawn and its units off, and a box that never had pages is left as it is.
func TestThePagesAnswerOnlyTheNamedReaderAndNobodyWithoutTheReaderOrTheKey(t *testing.T) {
	w := centralUp(t)
	w.withPages("reader@example.test")
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	text := w.host.Text(pagesCaddyfile)
	if !strings.Contains(text, `@reader header Tailscale-User-Login "reader@example.test"`) || !strings.Contains(text, "bind unix//run/factory-pages/caddy.sock|0600") ||
		!strings.HasSuffix(text, "\trespond 403\n}\n") || strings.Contains(text, "http://:") {
		t.Errorf("the Caddyfile is\n%s", text)
	}
	if !strings.Contains(w.host.Text("/etc/systemd/system/factory-pages-pull.service"), "git remote add origin git@github.com:acme/pages.git") ||
		!strings.Contains(w.host.Text(pagesUnit), "ExecStart=/usr/local/lib/factory-tools/caddy/1.2.3/caddy run --config "+pagesCaddyfile) ||
		w.host.Text("/usr/local/lib/factory-tools/caddy/1.2.3/caddy") != "caddy program" {
		t.Errorf("the pull unit is\n%s\nthe service\n%s", w.host.Text("/etc/systemd/system/factory-pages-pull.service"), w.host.Text(pagesUnit))
	}
	if !contains(w.host.Commands(), "tailscale serve --bg --https=443 unix:/run/factory-pages/caddy.sock") {
		t.Error("the route was not made")
	}

	for _, reader := range []string{`a"b`, "two words", ""} { // a login the server's matcher would read as more, or none
		w.withPages(reader)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatal(err)
		}
		if got := w.host.Text(pagesCaddyfile); strings.Contains(got, "@reader") || strings.Contains(got, "file_server") || !strings.Contains(got, "\trespond 403\n") {
			t.Errorf("reader %q: the Caddyfile is\n%s", reader, got)
		}
	}

	w.withPages("reader@example.test") // the key goes
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	delete(w.host.Files, pagesKey)
	w.host.Events = nil
	w.host.Answer = func(argv []string) (int, string, bool) {
		return 0, pagesServed, strings.Join(argv, " ") == "tailscale serve status --json"
	}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	cmds := w.host.Commands()
	if got := w.host.Text(pagesCaddyfile); strings.Contains(got, "file_server") || !contains(cmds, "tailscale serve --https=443 off") || !contains(cmds, "systemctl disable --now factory-pages.service factory-pages-pull.timer") {
		t.Errorf("a box that lost its key keeps\n%s\nafter %v", got, cmds)
	}

	never := centralUp(t)
	if err := never.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range never.host.Writes() {
		if strings.Contains(path, "pages") {
			t.Errorf("a box without the key wrote %s", path)
		}
	}
	if contains(never.host.Commands(), "systemctl disable --now factory-pages.service factory-pages-pull.timer") {
		t.Error("a box that never had pages was stopped")
	}
}

// A failure of the pages part of any kind (a command, a download that is not the pinned one, a file it needs, a hang) leaves the set-up successful and
// says one line; the landing's service files are as a set-up with no pages would have left them.
func TestAPagesFailureOfAnyKindLeavesTheSetUpSuccessfulAndSaysOneLine(t *testing.T) {
	causes := map[string]func(w *world){
		"a command": func(w *world) { w.host.Answer = failing("validate") },
		"the route": func(w *world) { w.host.Answer = failing("tailscale") },
		"the user": func(w *world) {
			w.host.Answer = func(argv []string) (int, string, bool) {
				return 1, "refused", argv[0] == "useradd" && argv[len(argv)-1] == "pages"
			}
		},
		"another archive": func(w *world) { w.fetch.CaddyArchive = []byte("not the pinned archive") },
		"no download":     func(w *world) { w.fetch.CaddyArchive = nil },
		"no settings":     func(w *world) { delete(w.host.Files, "/srv/factory/app/efiongs-fomo-pages.toml") },
		"a hang":          func(w *world) { w.host.Elapse = 200 * time.Second },
	}
	base := centralUp(t)
	base.noLogin() // no daemon: a hang would time its check out, which fails the set-up, not the pages
	if err := base.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	units := []string{"/etc/systemd/system/factory-pool.service", "/etc/systemd/system/factory-memory.service", "/etc/systemd/system/factory-provision.service"}
	for name, cause := range causes {
		w := centralUp(t)
		w.noLogin()
		w.withPages("reader@example.test")
		cause(w)
		if err := w.run(setup.Options{}); err != nil {
			t.Errorf("%s: the set-up failed: %v", name, err)
			continue
		}
		var lines []string
		for _, line := range w.host.Said() {
			if strings.Contains(line, "pages were not set up") {
				lines = append(lines, line)
			}
		}
		if len(lines) != 1 || strings.Contains(lines[0], "\n") {
			t.Errorf("%s: said %q", name, lines)
		}
		if name == "another archive" || name == "no download" {
			if w.host.Text("/usr/local/lib/factory-tools/caddy/1.2.3/caddy") != "" {
				t.Errorf("%s: a Caddy that is not the pinned one is installed", name)
			}
		}
		if got, want := w.host.Snapshot(units...), base.host.Snapshot(units...); got != want {
			t.Errorf("%s: the landing's services are\n%s\nwant\n%s", name, got, want)
		}
	}
}

func failing(word string) func(argv []string) (int, string, bool) {
	return func(argv []string) (int, string, bool) {
		return 1, "refused", contains(argv, word) || (len(argv) > 0 && argv[0] == word)
	}
}

// A Caddy already in place is left only when it is the pinned program: it is run by `validate` and the service, so another program there is replaced
// before anything runs it.
func TestACaddyThatIsNotThePinnedProgramIsReplacedBeforeItRuns(t *testing.T) {
	w := centralUp(t)
	w.withPages("reader@example.test")
	path := "/usr/local/lib/factory-tools/caddy/1.2.3/caddy"
	w.host.Files[path] = &settest.File{Data: []byte("not the pinned caddy"), Mode: 0o755}
	if err := w.run(setup.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := w.host.Text(path); got != "caddy program" {
		t.Errorf("the Caddy in place is %q", got)
	}
	for _, e := range w.host.Events {
		if e.Kind == "write" && e.Path == path {
			return
		}
		if e.Kind == "run" && len(e.Argv) > 0 && e.Argv[0] == path {
			t.Fatal("the Caddy was run before it was replaced")
		}
	}
	t.Error("the Caddy was never written")
}

// The pages repository is the release's pages file's own when it has one, else the box's setting [pages] repository_setting names; a refusal names the
// file and the key, never a value.
func TestThePagesRepositoryComesFromTheFileElseTheBoxSetting(t *testing.T) {
	const pagesFile = "/srv/factory/app/efiongs-fomo-pages.toml"
	pull := "/etc/systemd/system/factory-pages-pull.service"
	cases := map[string]struct {
		file, settings string
		want, refused  string
	}{
		"team-only file, key set":                {"team = \"X\"\n", "PAGES_REPOSITORY=https://github.com/example-org/pages-test\n", "git remote add origin git@github.com:example-org/pages-test.git", ""},
		"the file wins over the key":             {"repository = \"https://github.com/acme/pages.git\"\n", "PAGES_REPOSITORY=https://github.com/example-org/pages-test\n", "git@github.com:acme/pages.git", ""},
		"neither":                                {"team = \"X\"\n", "", "", "neither"},
		"a key that is no github.com repository": {"team = \"X\"\n", "PAGES_REPOSITORY=https://example.test/sentinel-value\n", "", "no github.com repository"},
	}
	for name, c := range cases {
		w := centralUp(t)
		w.withPages("reader@example.test")
		w.box.Pages.RepositorySetting = "PAGES_REPOSITORY"
		w.host.Files[pagesFile] = &settest.File{Data: []byte(c.file)}
		w.host.Files[settingsEnv].Data = []byte("PAGES_READER=reader@example.test\n" + c.settings)
		if err := w.run(setup.Options{}); err != nil {
			t.Fatalf("%s: the set-up failed: %v", name, err)
		}
		if c.refused == "" {
			if got := w.host.Text(pull); !strings.Contains(got, c.want) {
				t.Errorf("%s: the pull unit is\n%s", name, got)
			}
			continue
		}
		var said string
		for _, line := range w.host.Said() {
			if strings.Contains(line, "pages were not set up") {
				said = line
			}
		}
		if !strings.Contains(said, c.refused) || !strings.Contains(said, pagesFile[strings.LastIndex(pagesFile, "/")+1:]) || !strings.Contains(said, "PAGES_REPOSITORY") || strings.Contains(said, "sentinel-value") {
			t.Errorf("%s: said %q", name, said)
		}
		if w.host.Text(pull) != "" {
			t.Errorf("%s: pages stayed on", name)
		}
	}
}
