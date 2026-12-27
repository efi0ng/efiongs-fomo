package setup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup/settest"
)

const (
	releasePool = `prefix = "example-review-"
max_pods = 9
lease_minutes = 15
idle_minutes = 5
backstop_minutes = 15

[broker]
listen = "@TAILNET_IP@:4222"
store_dir = "/var/lib/nats/js"
url = "nats://@TAILNET_IP@:4222"
credentials_file = "@CREDENTIALS_FILE@"

[landing]
reserve = 1
name_prefix = "example-ci-"
`
	// The box's own file: its address filled in, its own comments, and limits a release has since changed.
	boxPool = `# the box's own pool file
prefix = "example-review-"  # kept
max_pods = 6
lease_minutes = 10
idle_minutes = 5
backstop_minutes = 15

[broker]
listen = "100.64.0.9:4222"
store_dir = "/var/lib/nats/js"
url = "nats://100.64.0.9:4222"
credentials_file = "/etc/pod-pool/pool.json"

[landing]
reserve = 1  # kept
name_prefix = "example-ci-"
`
	releaseKeys = "# key names\n[keys]\nbucket = \"BUCKET_NAME\"\nwrite = \"LOG_KEY\"\n"
	boxStore    = "# the box's store\n[keys]\nbucket = \"OLD_BUCKET\"\n\n[broker]\nurl = \"nats://100.64.0.9:4222\"\ndriver_credentials = \"/etc/pod-pool/driver.json\"\n\n[serve]\nkinds = [\"runs\"]\n"
)

// pinFor is a nats-server pin built for the archive made here: the real one is checked against a download, which a test does not make.
func pinFor(t *testing.T) (setup.NatsPin, []byte, []byte) {
	t.Helper()
	program := []byte("nats-server program")
	var archive bytes.Buffer
	zw := gzip.NewWriter(&archive)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: "nats/nats-server", Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(program)
	tw.Close()
	zw.Close()
	sum := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	return setup.NatsPin{Version: "v0", SHA256: sum(archive.Bytes()), MemberPath: "nats/nats-server", MemberSHA256: sum(program)}, archive.Bytes(), program
}

// caddyFor is a pages server pin built for the archive made here, as pinFor is for nats-server.
func caddyFor(t *testing.T) (setup.CaddyPin, []byte) {
	t.Helper()
	var archive bytes.Buffer
	zw := gzip.NewWriter(&archive)
	tw := tar.NewWriter(zw)
	program := []byte("caddy program")
	if err := tw.WriteHeader(&tar.Header{Name: "caddy", Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(program)
	tw.Close()
	zw.Close()
	sum := sha512.Sum512(archive.Bytes())
	program256 := sha256.Sum256(program)
	return setup.CaddyPin{Version: "1.2.3", SHA512: hex.EncodeToString(sum[:]), Member: "caddy", ProgramSHA256: hex.EncodeToString(program256[:])}, archive.Bytes()
}

// world is a box, a fake host and the programs a release pins.
type world struct {
	box   *cibox.Box
	host  *settest.Host
	fetch *settest.Fetch
	nats  setup.NatsPin
	caddy setup.CaddyPin
}

// baseWorld is a box, a fake host and the programs a release pins.
func baseWorld(t *testing.T, box *cibox.Box) *world {
	t.Helper()
	pin, archive, _ := pinFor(t)
	caddy, caddyArchive := caddyFor(t)
	return &world{box: box, host: settest.New(), nats: pin, caddy: caddy, fetch: &settest.Fetch{
		Archive: archive, CaddyArchive: caddyArchive, Fails: map[string]error{},
		Programs: map[string][]byte{"pod-pool": []byte("pool v1"), "cistore": []byte("cistore v1"), "job-runner": []byte("jobs v1"), "needs-you": []byte("needs v1"), "landing": []byte("landing v1"), "review": []byte("review v1")},
	}}
}

func (w *world) run(opt setup.Options) error {
	opt.Caddy = w.caddy
	return setup.Run(w.box, w.host, w.fetch, w.nats, opt)
}

// dump is everything a set-up did to the fake box, in order, then the files it leaves with their owner and mode: the box's texts and layout.
func (w *world) dump() string {
	var b strings.Builder
	for _, e := range w.host.Events {
		fmt.Fprintf(&b, "%s path=%s owner=%s group=%s mode=%o argv=%q\n%s\n--\n", e.Kind, e.Path, e.Owner, e.Group, e.Mode, e.Argv, e.Text)
	}
	names := make([]string, 0, len(w.host.Files))
	for name := range w.host.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f := w.host.Files[name]
		fmt.Fprintf(&b, "file %s %s:%s %o\n%s\n==\n", name, f.Owner, f.Group, f.Mode, f.Data)
	}
	return b.String()
}

func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) && i < len(g); i++ {
		if w[i] != g[i] {
			return fmt.Sprintf("line %d\nwant: %s\n got: %s", i+1, w[i], g[i])
		}
	}
	return fmt.Sprintf("one is longer: %d lines against %d", len(w), len(g))
}

// What follows is the one box's, for the tests that go with it.

const (
	oneBoxJobConfig  = "/srv/box/.config/example-ci/job-runner.toml"
	oneBoxDaemonFile = "/etc/landing/daemons/example.toml"
	oneBoxStartPath  = "/srv/box/bin/landing"
	oneBoxAppKey     = "/srv/box/github-app.pem"
	oneBoxSecrets    = "/srv/box/secrets.env"
	oneBoxSettings   = "/srv/box/settings.env"
	oneBoxRepos      = `[[repo]]
name = "acme/project"
marker = "p-review"
config = "tools/review.toml"
template = "docs/review.md"

[[repo]]
name = "acme/other"
marker = "o-review"
config = "review.toml"
template = "docs/review.md"
template_from = "acme/project"
`
)

var master = setup.Options{Target: "master"}

func newWorld(t *testing.T) *world {
	t.Helper()
	box := boxtest.Box(t)
	box.Landing.ScopeUser = "scope"
	box.Landing.ScopeCommand = []string{"/usr/bin/scope", "--json"}
	box.Landing.DeployKey = "/srv/box/.ssh/deploy"
	box.Landing.BotLogin = "example-bot[bot]"
	box.Landing.BotName = "example-bot[bot]"
	box.Landing.BotEmail = "1+example-bot[bot]@users.noreply.example.test"
	w := baseWorld(t, box)
	w.release(releasePool, releaseKeys)
	return w
}

// release puts a release's own files in the folder it runs from.
func (w *world) release(poolFile, keys string) {
	w.host.Files["/srv/box/project/tools/box/pod-pool.toml"] = &settest.File{Data: []byte(poolFile)}
	w.host.Files["/srv/box/project/tools/cistore.toml"] = &settest.File{Data: []byte(keys)}
}

// inUse is a box already running: its pool file, store file, and secrets file naming the keys.
func (w *world) inUse() {
	w.host.Files["/etc/pod-pool/pod-pool.toml"] = &settest.File{Data: []byte(boxPool), Owner: "ci", Group: "ci", Mode: 0o640}
	w.host.Files["/etc/pod-pool/cistore.toml"] = &settest.File{Data: []byte(boxStore), Owner: "ci", Group: "ci", Mode: 0o644}
	w.host.Files["/srv/box/secrets.env"] = &settest.File{Data: []byte("BUCKET_NAME=b\nLOG_KEY=k\n"), Owner: "ci", Group: "ci", Mode: 0o600}
}

// withDaemon gives the one box what its daemon needs: the App's client id and key, the project's list of review repositories and its periods.
func (w *world) withDaemon() {
	w.host.Files[oneBoxSecrets] = &settest.File{Data: []byte("BUCKET_NAME=b\nLOG_KEY=k\nAPP_CLIENT_ID=Iv1.example\n"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files[oneBoxAppKey] = &settest.File{Data: []byte("key"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files[oneBoxSettings] = &settest.File{Data: []byte("SWEEP_SUITE_DAYS=2\nSWEEP_CHECK_DAYS=0\n"), Owner: "ci", Group: "ci", Mode: 0o600}
	w.host.Files["/srv/box/project/tools/review_repos.toml"] = &settest.File{Data: []byte(oneBoxRepos)}
}
