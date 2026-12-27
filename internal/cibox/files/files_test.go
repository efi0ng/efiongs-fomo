package files_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
)

const (
	live    = "example-factory"
	trial   = "factory-trial-t1"
	product = "example-product"
	ip      = "100.64.0.7"
)

// write is a file the box was given.
type write struct {
	path, owner, mode string
	content           string
}

// fakeBox is the box over ssh: its files, with a write that is whole or not at all and refuses when the file is not what the command was made from (the
// checks the real command makes; remote's tests run it).
type fakeBox struct {
	mu         sync.Mutex
	files      map[string]string
	writes     []write
	commands   []string
	failOn     map[string]int // a path whose write ends with this code, the old file kept
	jobs       string         // the job service's reply to `list`
	restart    int
	inactive   bool  // the pool's unit is stopped: is-active says so, a try-restart leaves it so
	activeCode int   // is-active's exit when not inactive (ssh's 255 for a lost connection); 0 is a running unit
	readErr    error // a read of the pool's keys file that fails
	// beforeWrite runs once, as the first write begins: another command's whole run, meanwhile.
	beforeWrite func()
	// beforeFile runs as each write of a path begins.
	beforeFile func(path string)
}

var (
	moveRe  = regexp.MustCompile(`mv -f (\S+) (\S+); \}`)
	sinceRe = regexp.MustCompile(`= ([0-9a-f]{64}) \] \|\| \{ rm`)
	ownerRe = regexp.MustCompile(`chown (\S+):\S+ \S+ && chmod (\d+)`)
)

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func (b *fakeBox) Run(_ context.Context, _, command string, stdin []byte, _ time.Duration) (remote.Result, error) {
	b.mu.Lock()
	b.commands = append(b.commands, command)
	hook := b.beforeWrite
	if m := moveRe.FindStringSubmatch(command); m != nil && hook != nil {
		b.beforeWrite = nil
		b.mu.Unlock()
		hook()
		b.mu.Lock()
	}
	defer b.mu.Unlock()
	if m := moveRe.FindStringSubmatch(command); m != nil && b.beforeFile != nil {
		b.beforeFile(m[2])
	}
	switch {
	case strings.HasPrefix(command, "mkdir -p "):
		return remote.Result{}, nil
	case strings.HasPrefix(command, "if [ -e "):
		path := strings.Fields(command)[3]
		if b.readErr != nil && path == "/etc/pod-pool/pool.env" {
			return remote.Result{}, b.readErr
		}
		text, ok := b.files[path]
		if !ok {
			return remote.Result{Code: 44}, nil // the read's own exit for a file that is not there
		}
		return remote.Result{Output: text}, nil
	case strings.Contains(command, "is-active"):
		if b.inactive {
			return remote.Result{Code: 3}, nil
		}
		return remote.Result{Code: b.activeCode}, nil
	case strings.Contains(command, "job-runner"):
		return remote.Result{Output: b.jobs}, nil
	case strings.Contains(command, "try-restart"):
		return remote.Result{Code: b.restart}, nil
	}
	m := moveRe.FindStringSubmatch(command)
	if m == nil {
		return remote.Result{}, errors.New("a command the box does not know")
	}
	path := m[2]
	if code := b.failOn[path]; code != 0 {
		return remote.Result{Code: code}, nil
	}
	if s := sinceRe.FindStringSubmatch(command); s != nil && s[1] != sum(b.files[path]) {
		return remote.Result{Code: remote.ChangedExit}, nil
	}
	o := ownerRe.FindStringSubmatch(command)
	b.files[path] = string(stdin)
	b.writes = append(b.writes, write{path, o[1], o[2], string(stdin)})
	return remote.Result{}, nil
}

type onlineBox struct{ names []string }

func (o onlineBox) Status(context.Context) (tailnet.Status, error) {
	st := tailnet.Status{Peer: map[string]tailnet.Peer{}}
	for _, n := range o.names {
		st.Peer[n] = tailnet.Peer{HostName: n, Online: true, TailscaleIPs: []string{ip}}
	}
	return st, nil
}

type values map[string]string

func (v values) Get(n string) string { return v[n] }

type rig struct {
	t      *testing.T
	box    *fakeBox
	vals   values
	out    bytes.Buffer
	cibox  *cibox.Box
	cap    float64
	capErr error
	login  string
	home   string
}

// newRig is a central Droplet of a box file with a pages key, and a box with two settings of its own.
func newRig(t *testing.T) *rig {
	t.Helper()
	b := boxtest.Central(t)
	home := t.TempDir()
	r := &rig{t: t, cibox: b, cap: 2.00, login: "example-bot[bot]", home: home}
	r.box = &fakeBox{files: map[string]string{b.SettingsFile(): "OWNER=me\nREADY_LIMIT=300\n"}, jobs: `{"ok":true,"jobs":[]}`}
	r.vals = values{"RUNPOD_API_KEY_FOR_POOL": "sentinel-pool", "APP_CLIENT_ID": "id-1", "CI_STORE_BUCKET": "sentinel-bucket"}
	for name, text := range map[string]string{"app.pem": "sentinel-app\r\n", "pages.key": "sentinel-pages\n"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.vals["APP_KEY_FILE"], r.vals["PAGES_KEY_FILE"] = filepath.Join(home, "app.pem"), filepath.Join(home, "pages.key")
	return r
}

// newProductRig is newRig on the box file's product box, whose product sets a ready limit and lets its spend cap be set.
func newProductRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	central := r.cibox
	central.Names.Settable = append(central.Names.Settable, "SPEND_CAP", "READY_LIMIT")
	box := central.ProductBoxOf(central.Central.Products[0])
	toml := strings.Replace(boxtest.ProductFactoryToml, "spend_default", "ready_key = \"READY_LIMIT\"\nspend_default", 1)
	if err := box.ReadProduct(toml, boxtest.ProductSettings); err != nil {
		t.Fatal(err)
	}
	r.cibox = box
	r.box.files = map[string]string{box.SettingsFile(): "OWNER=me\nREADY_LIMIT=300\n"}
	return r
}

func (r *rig) deps() files.Deps {
	return files.Deps{
		Box: r.cibox, Values: r.vals, Tailnet: onlineBox{[]string{live, trial, product}}, SSH: r.box, Out: &r.out,
		Ceiling:  func(context.Context) (float64, error) { return r.cap, r.capErr },
		AppLogin: func(context.Context, string, string) (string, error) { return r.login, nil },
	}
}

func (r *rig) set(assignment string, once bool, name string) error {
	return files.Set(context.Background(), r.deps(), files.SetOptions{Assignment: assignment, Once: once, Name: name})
}

func (r *rig) said() string { return strings.TrimSpace(r.out.String()) }

// A change is written whole with its owner and mode, keeps the box's other settings in their order, and says when the job takes it: at once when no job
// runs, later when one does or the service does not answer; a schedule's period goes through the daemon's update; a once change goes to the other file.
func TestASettingIsWrittenWholeAndTheLineSaysWhenItIsUsed(t *testing.T) {
	r := newProductRig(t)
	if err := r.set("READY_LIMIT=450", false, product); err != nil {
		t.Fatal(err)
	}
	w := r.box.writes[0]
	if w.path != "/srv/factory/settings.env" || w.owner != "factory" || w.mode != "600" || w.content != "OWNER=me\nREADY_LIMIT=450\n" {
		t.Errorf("wrote %+v", w)
	}
	want := "READY_LIMIT set in /srv/factory/settings.env on example-product; the job service restarted to take it"
	if r.said() != want {
		t.Errorf("said %q, want %q", r.said(), want)
	}
	for name, c := range map[string]struct {
		jobs, key string
		once      bool
		restart   int
		want      string
	}{
		"a job runs":      {jobs: `{"ok":true,"jobs":[{"id":"j1","state":"running"}]}`, key: "READY_LIMIT", want: "(one runs): run the same command again once the box is idle"},
		"no answer":       {jobs: `not json`, key: "READY_LIMIT", want: "(the service did not answer): run the same command again once the box is idle"},
		"restart refused": {jobs: `{"ok":true,"jobs":[]}`, key: "READY_LIMIT", restart: 1, want: "the job service did not restart: run the same command again"},
		"once":            {jobs: `{"ok":true,"jobs":[]}`, key: "SPEND_CAP", once: true, want: "/srv/factory/settings.once.env on example-product; the next landing reads it, then it is gone"},
	} {
		r := newProductRig(t)
		r.box.jobs, r.box.restart = c.jobs, c.restart
		if err := r.set(c.key+"=2", c.once, product); err != nil || !strings.HasSuffix(r.said(), c.want) {
			t.Errorf("%s: %v, said %q, want ending %q", name, err, r.said(), c.want)
		}
	}
	period := newRig(t) // a schedule is the central daemon's
	period.cibox.Names.Settable = append(period.cibox.Names.Settable, "SWEEP_SUITE_DAYS")
	if err := period.set("SWEEP_SUITE_DAYS=2", false, live); err != nil || !strings.HasSuffix(period.said(), "the daemon uses the value after its next update") {
		t.Errorf("a period: %v, said %q", err, period.said())
	}
}

// What is refused is refused with one line and nothing written: a name that is no setting, a secret, a once change the product box does not take, a value the file
// cannot hold, and a spend cap above its approved ceiling, below the floor, not a number, or with no approved ceiling to read. A product box lists no
// secret, so there a secret's name is no setting; the central Droplet says it is a secret.
func TestASettingThatMayNotBeSetIsRefusedWithOneLineAndNothingIsWritten(t *testing.T) {
	for name, c := range map[string]struct {
		assignment, want string
		once, central    bool
		capErr           error
	}{
		"not a setting": {assignment: "OTHER=1", want: "OTHER is not a setting"},
		"a secret":      {assignment: "RUNPOD_API_KEY_FOR_POOL=x", want: "RUNPOD_API_KEY_FOR_POOL is a secret: `ci-box secrets push`", central: true},
		"no equals":     {assignment: "READY_LIMIT", want: "give the setting as KEY=VALUE"},
		"not once":      {assignment: "READY_LIMIT=5", want: "cannot be set once", once: true},
		"over ceiling":  {assignment: "SPEND_CAP=2.50", want: "must be dollars from 0.10 to 2.00"},
		"under floor":   {assignment: "SPEND_CAP=0.05", want: "must be dollars from 0.10 to 2.00"},
		"not a number":  {assignment: "SPEND_CAP=lots", want: "must be dollars from 0.10 to 2.00"},
		"no ceiling":    {assignment: "SPEND_CAP=0.50", want: "SPEND_CAP has no approved ceiling to read", capErr: errors.New("none")},
		"line break":    {assignment: "READY_LIMIT=a\nb", want: "READY_LIMIT: the value has a line break"},
	} {
		r, box := newProductRig(t), product
		if c.central {
			r, box = newRig(t), live
		}
		r.capErr = c.capErr
		err := r.set(c.assignment, c.once, box)
		if !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), c.want) || strings.Count(r.said(), "\n") != 0 || len(r.box.writes) != 0 {
			t.Errorf("%s: %v, said %q, writes %v", name, err, r.said(), r.box.writes)
		}
	}
	for _, ceiling := range []float64{math.NaN(), math.Inf(1)} { // a ceiling that is no number bounds nothing
		r := newProductRig(t)
		r.cap = ceiling
		if err := r.set("SPEND_CAP=999999", false, product); !errors.Is(err, files.ErrRefused) || len(r.box.writes) != 0 {
			t.Errorf("ceiling %v: %v, writes %v", ceiling, err, r.box.writes)
		}
	}
	r := newProductRig(t)
	if err := r.set("SPEND_CAP=2.00", false, product); err != nil || len(r.box.writes) != 1 {
		t.Errorf("a cap at its ceiling: %v, writes %v", err, r.box.writes)
	}
}

// Two changes at once never lose one: the second command's write finds the file changed since it was read, writes nothing and says so, so a change
// reported as set is in the file.
func TestTwoChangesAtOnceNeverLoseOneThatWasReportedAsSet(t *testing.T) {
	r := newProductRig(t)
	other := newProductRig(t)
	other.box = r.box
	r.box.beforeWrite = func() {
		if err := other.set("SPEND_CAP=1", false, product); err != nil {
			t.Error(err, other.said())
		}
	}
	err := r.set("READY_LIMIT=450", false, product)
	if !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "changed meanwhile; nothing was written, run it again") {
		t.Errorf("%v, said %q", err, r.said())
	}
	if got := r.box.files[r.cibox.SettingsFile()]; got != "OWNER=me\nREADY_LIMIT=300\nSPEND_CAP=1\n" {
		t.Errorf("the file holds %q", got)
	}
}

func pushRig(t *testing.T) *rig {
	r := newRig(t)
	r.box.files[r.cibox.SecretsFile()] = "RUNPOD_API_KEY_FOR_POOL=old\n"
	return r
}

func (r *rig) push(name string) error {
	return files.Push(context.Background(), r.deps(), files.PushOptions{Name: name})
}

// A push says the keys' names, never a value: the App's key goes first (its line breaks made line feeds), then the secrets, whose App key is a path on the
// box, then the pages key to the pages user's own file and never into the secrets file.
func TestAPushSendsTheKeysFirstAndTheSecretsAndSaysNamesOnly(t *testing.T) {
	r := pushRig(t)
	if err := r.push(live); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, w := range r.box.writes {
		paths = append(paths, w.path+" "+w.owner)
	}
	want := []string{"/srv/factory/github-app.pem factory", "/srv/factory/secrets.env factory", "/etc/pod-pool/pool.env factory", "/var/lib/pages/.ssh/pages_read pages"}
	if strings.Join(paths, "|") != strings.Join(want, "|") {
		t.Fatalf("wrote %v, want %v", paths, want)
	}
	if r.box.writes[0].content != "sentinel-app\n" || r.box.writes[1].content != "APP_CLIENT_ID=id-1\nRUNPOD_API_KEY_FOR_POOL=sentinel-pool\nAPP_KEY_FILE=/srv/factory/github-app.pem\n" {
		t.Errorf("contents %q", r.box.writes)
	}
	if strings.Contains(r.box.writes[1].content, "sentinel-pages") || strings.Contains(r.box.writes[1].content, "pages_read") {
		t.Error("the pages key is in the secrets file")
	}
	if !strings.HasPrefix(r.said(), "/srv/factory/secrets.env on example-factory rewritten with 3 keys: APP_CLIENT_ID, RUNPOD_API_KEY_FOR_POOL, APP_KEY_FILE\n") || strings.Contains(r.said(), "sentinel") {
		t.Errorf("said %q", r.said())
	}
}

// A push is refused, with nothing sent, for an App that is not the landing bot, for a required secret that is not here, and for an App key file that is gone.
func TestAPushIsRefusedBeforeAnythingIsSent(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*rig)
		want   string
	}{
		"another App":  {func(r *rig) { r.login = "session[bot]" }, "signs in as session[bot]; the box's daemon must be example-bot[bot]"},
		"missing":      {func(r *rig) { delete(r.vals, "RUNPOD_API_KEY_FOR_POOL") }, "not sent, missing here: RUNPOD_API_KEY_FOR_POOL"},
		"no key file":  {func(r *rig) { r.vals["APP_KEY_FILE"] = "/nowhere/app.pem" }, "not sent, missing here: APP_KEY_FILE"},
		"not the live": {func(r *rig) {}, "'other' is not a trial name"},
	} {
		r := pushRig(t)
		c.change(r)
		name2 := live
		if name == "not the live" {
			name2 = "other"
		}
		if err := r.push(name2); !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), c.want) || len(r.box.writes) != 0 || strings.Contains(r.said(), "/nowhere/") {
			t.Errorf("%s: %v, said %q, writes %v", name, err, r.said(), r.box.writes)
		}
	}
}

// A push that fails part way leaves the old secrets file whole: the failed write replaces nothing, and an unreachable box says so.
func TestAPushThatFailsPartWayLeavesTheOldSecretsFileWhole(t *testing.T) {
	r := pushRig(t)
	r.box.failOn = map[string]int{r.cibox.SecretsFile(): 1}
	err := r.push(live)
	if !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "the write of /srv/factory/secrets.env failed (exit 1); the old file is as it was") {
		t.Errorf("%v, said %q", err, r.said())
	}
	if r.box.files[r.cibox.SecretsFile()] != "RUNPOD_API_KEY_FOR_POOL=old\n" {
		t.Errorf("the secrets file holds %q", r.box.files[r.cibox.SecretsFile()])
	}
	r = pushRig(t)
	r.box.failOn = map[string]int{r.cibox.AppKey(): 255}
	if err := r.push(live); !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "could not reach the box (ssh exit 255); nothing was changed") || r.box.files[r.cibox.SecretsFile()] != "RUNPOD_API_KEY_FOR_POOL=old\n" {
		t.Errorf("%v, said %q", err, r.said())
	}
}

// A push to a trial sends only its own secrets, to its secrets file: no GitHub, caretaker or pages key, however many of them this computer has.
func TestAPushToATrialSendsNoGitHubCaretakerOrPagesKey(t *testing.T) {
	caretaker := func(t *testing.T) *rig {
		t.Helper()
		r := pushRig(t)
		b, err := cibox.CentralBox(boxtest.CentralCaretakerText(), "central.toml", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		b.Secrets.Trial = append(b.Secrets.Trial, "CI_STORE_BUCKET")
		r.cibox = b
		return r
	}
	r := caretaker(t)
	delete(r.vals, "CI_STORE_BUCKET")
	r.vals["CARETAKER_KEY_FILE"] = r.vals["APP_KEY_FILE"]
	if err := r.push(trial); err != nil {
		t.Fatal(err)
	}
	if len(r.box.writes) != 2 || r.box.writes[0].path != "/srv/factory/secrets.env" || r.box.writes[0].content != "RUNPOD_API_KEY_FOR_POOL=sentinel-pool\n" || r.box.writes[1].path != "/etc/pod-pool/pool.env" {
		t.Errorf("wrote %+v", r.box.writes)
	}
	if !strings.Contains(r.said(), "not set here, so not sent (cistore serve runs without them): CI_STORE_BUCKET") || !strings.Contains(r.said(), "rewritten with 1 keys: RUNPOD_API_KEY_FOR_POOL") || strings.Contains(r.said(), "sentinel") {
		t.Errorf("said %q", r.said())
	}
	r = caretaker(t)
	delete(r.vals, "RUNPOD_API_KEY_FOR_POOL")
	if err := r.push(trial); !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "not sent, missing here: RUNPOD_API_KEY_FOR_POOL") || len(r.box.writes) != 0 {
		t.Errorf("%v, said %q", err, r.said())
	}
}

// A push, live or trial, makes the pool's keys file what a start writes and restarts the pool to take it only when the file differs: the first push writes and
// restarts, an unchanged one writes and restarts nothing. The lines name keys, never a value.
func TestAPushRestartsThePoolOnlyWhenItsKeysFileChanged(t *testing.T) {
	for _, name := range []string{live, trial} {
		r := pushRig(t)
		if err := r.push(name); err != nil {
			t.Fatal(name, err)
		}
		var pool *write
		for i, w := range r.box.writes {
			if w.path == "/etc/pod-pool/pool.env" {
				pool = &r.box.writes[i]
			}
		}
		if pool == nil || pool.owner != "factory" || pool.mode != "600" || pool.content != "RUNPOD_API_KEY_FOR_POOL=sentinel-pool\n" || strings.Contains(strings.Join(r.box.commands, "\n"), "sentinel") {
			t.Fatalf("%s: wrote %+v", name, r.box.writes)
		}
		if !strings.Contains(r.said(), "/etc/pod-pool/pool.env on "+name+" rewritten (RUNPOD_API_KEY_FOR_POOL); factory-pool restarted to take them") || strings.Contains(r.said(), "sentinel") {
			t.Errorf("%s: said %q", name, r.said())
		}
		before, restarts := len(r.box.writes), countOf(r.box.commands, "try-restart factory-pool")
		r.out.Reset()
		if err := r.push(name); err != nil {
			t.Fatal(name, err)
		}
		after := countOf(r.box.commands, "try-restart factory-pool")
		if restarts != 1 || after != 1 || !strings.Contains(r.said(), "/etc/pod-pool/pool.env on "+name+" unchanged (RUNPOD_API_KEY_FOR_POOL); the pool was not restarted") {
			t.Errorf("%s: restarts %d then %d, said %q", name, restarts, after, r.said())
		}
		for _, w := range r.box.writes[before:] {
			if w.path == "/etc/pod-pool/pool.env" {
				t.Errorf("%s: an unchanged keys file was written again", name)
			}
		}
	}
}

func countOf(commands []string, part string) int {
	n := 0
	for _, c := range commands {
		if strings.Contains(c, part) {
			n++
		}
	}
	return n
}

// A failed write of the pool's keys file or a failed restart ends the push with an error that says the pool still runs on the old keys, and the restart's also
// gives the command to run, since a second push finds the file unchanged.
func TestAFailedPoolKeysWriteOrRestartSaysThePoolRunsOnTheOldKeys(t *testing.T) {
	r := pushRig(t)
	r.box.failOn = map[string]int{"/etc/pod-pool/pool.env": 1}
	err := r.push(live)
	if !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "the pool still runs on the old keys") || countOf(r.box.commands, "try-restart") != 0 {
		t.Errorf("write: %v, said %q", err, r.said())
	}
	r = pushRig(t)
	r.box.restart = 5
	err = r.push(live)
	if !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "the pool still runs on the old keys") || !strings.Contains(r.said(), "`systemctl try-restart factory-pool`") || strings.Contains(r.said(), "sentinel") {
		t.Errorf("restart: %v, said %q", err, r.said())
	}
}

// The pool's keys file holds every provider's key, for a trial as a start writes it (its pool does not start without each one), never another secret. A pool that is not
// running is said so, not "restarted"; a missing keys file is made even when it holds nothing, so the service's EnvironmentFile is there; a read that fails
// after the secrets were written does not say nothing was changed.
func TestThePoolKeysFileIsMadeFromTheBoxsOwnKeysAndSaysWhatBecameOfThePool(t *testing.T) {
	two := func(t *testing.T) *rig {
		t.Helper()
		r := pushRig(t)
		text := strings.Replace(boxtest.CentralText, "[[product]]", "[[pods.provider]]\nname = \"vast\"\nkey_secret = \"SECOND_POOL_KEY\"\ncards = [\"Example Card\"]\n\n[[product]]", 1)
		text = strings.Replace(text, `box = ["APP_CLIENT_ID", `, `box = ["APP_CLIENT_ID", "SECOND_POOL_KEY", `, 1)
		b, err := cibox.CentralBox(text, "central.toml", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		r.cibox, r.vals["SECOND_POOL_KEY"] = b, "sentinel-second"
		return r
	}
	want := "RUNPOD_API_KEY_FOR_POOL=sentinel-pool\nSECOND_POOL_KEY=sentinel-second\n"
	for _, name := range []string{live, trial} {
		r := two(t)
		r.box.inactive = true
		if err := r.push(name); err != nil {
			t.Fatal(name, err)
		}
		if got := r.box.files["/etc/pod-pool/pool.env"]; got != want {
			t.Errorf("%s: the pool's keys file holds %q, want %q", name, got, want)
		}
		if !strings.Contains(r.said(), "factory-pool is not running, so it takes them when it starts") || strings.Contains(r.said(), "restarted") || countOf(r.box.commands, "try-restart") != 0 {
			t.Errorf("%s: said %q", name, r.said())
		}
	}
	r := pushRig(t)
	delete(r.vals, "RUNPOD_API_KEY_FOR_POOL")
	r.cibox.Secrets.Required = nil // a box whose list does not require the provider's key, so this computer may hold none
	if err := r.push(live); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.box.files["/etc/pod-pool/pool.env"]; !ok || got != "" || !strings.Contains(r.said(), "rewritten (none)") {
		t.Errorf("a missing keys file: holds %q (made %v), said %q", got, ok, r.said())
	}
	r = pushRig(t)
	r.box.readErr = errors.New("connection reset")
	if err := r.push(live); !errors.Is(err, files.ErrRefused) || !strings.Contains(r.said(), "the pool still runs on the old keys") || strings.Contains(r.said(), "nothing was changed") || r.box.files[r.cibox.SecretsFile()] == "RUNPOD_API_KEY_FOR_POOL=old\n" {
		t.Errorf("%v, said %q", err, r.said())
	}
}

// Only is-active's own "not running" (3) skips the restart: a probe that ssh could not finish (255) is no proof the pool is stopped, so the push tries the
// restart and says what came of it, never that the pool takes the keys when it starts.
func TestAPoolProbeThatSSHCouldNotFinishIsNotTakenForAStoppedPool(t *testing.T) {
	r := pushRig(t)
	r.box.activeCode = 255
	if err := r.push(live); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.said(), "is not running") || countOf(r.box.commands, "try-restart") != 1 || !strings.Contains(r.said(), "restarted to take them") {
		t.Errorf("said %q, commands %q", r.said(), r.box.commands)
	}
}

// A product box takes the settings its jobs read and the box file lists, under its own product's spend ceiling; a
// central Droplet, which runs no product's job, takes none of them and says what reads the ones it does take.
func TestSettingsSetOnACentralDropletAndItsProductBox(t *testing.T) {
	central := boxtest.Central(t)
	central.Names.Settable = append(central.Names.Settable, "SPEND_CAP")
	product := central.ProductBoxOf(central.Central.Products[0])
	if err := product.ReadProduct(boxtest.ProductFactoryToml, boxtest.ProductSettings); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		box        *cibox.Box
		assignment string
		once       bool
		want       string
		written    string
	}{
		{box: product, assignment: "SPEND_CAP=1.5", want: "on example-product; the job service restarted to take it", written: "SPEND_CAP=1.5\n"},
		{box: product, assignment: "SPEND_CAP=3", want: "must be dollars from 0.10 to 2.00"},
		{box: product, assignment: "PAGES_READER=me", want: "is not a setting of acme/project's product box"},
		{box: product, assignment: "SPEND_CAP=1", once: true, want: "/srv/factory/settings.once.env on example-product; the next landing reads it, then it is gone"},
		{box: central, assignment: "SPEND_CAP=1", once: true, want: "--once is for"},
		{box: central, assignment: "SPEND_CAP=1", want: "nothing on the central Droplet reads SPEND_CAP"},
		{box: central, assignment: "PAGES_READER=me", want: "the pages take it at the next set-up", written: "PAGES_READER=me\n"},
	} {
		r := newRig(t)
		r.cibox, r.box.files = c.box, map[string]string{}
		d := r.deps()
		d.Tailnet = onlineBox{[]string{"example-factory", "example-product"}}
		err := files.Set(context.Background(), d, files.SetOptions{Assignment: c.assignment, Once: c.once, Name: c.box.Droplet.Name})
		refused := c.written == "" && !strings.HasSuffix(c.want, "then it is gone")
		if (err != nil) != refused || !strings.Contains(r.said(), c.want) || r.box.files["/srv/factory/settings.env"] != c.written {
			t.Errorf("%s on %s (once %v): %v, said %q, wrote %q", c.assignment, c.box.Droplet.Name, c.once, err, r.said(), r.box.files["/srv/factory/settings.env"])
		}
	}
}

// A serving trial is pushed what the live box is, its App's key and secrets and, with a box file push, the deploy keys;
// no live product box is sent one.
func TestAServingTrialIsPushedWhatTheLiveBoxIs(t *testing.T) {
	const serving = "factory-trial-t1"
	r := newRig(t)
	r.cibox = boxtest.Central(t)
	r.box.files = map[string]string{cibox.BoxCopy: "old\n", cibox.ProductCopy: boxNote}
	r.vals["APP_KEY_FILE"], r.vals["RUNPOD_API_KEY_FOR_POOL"] = filepath.Join(r.home, "app.pem"), "sentinel-pool"
	d := r.deps()
	d.Home, d.Serving, d.Tailnet = r.home, true, onlineBox{[]string{serving, "example-product"}}
	if err := os.MkdirAll(filepath.Join(r.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home, filepath.FromSlash(cibox.DefaultDeployKeyFile)), []byte("sentinel-deploy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := files.Push(context.Background(), d, files.PushOptions{Name: serving}); err != nil {
		t.Fatal(err, r.said())
	}
	if r.box.files[r.cibox.AppKey()] != "sentinel-app\n" || !strings.Contains(r.box.files[r.cibox.SecretsFile()], "APP_CLIENT_ID=id-1") {
		t.Errorf("a serving trial's push: %v, said %s", r.box.files, r.said())
	}
	if err := files.PushBox(context.Background(), d, serving); err != nil {
		t.Fatal(err, r.said())
	}
	if r.box.files[productKey] != "sentinel-deploy\n" || r.box.files["/srv/product/deploy"] != "" || r.box.files[cibox.BoxCopy] != boxtest.CentralText {
		t.Errorf("a serving trial's box push: %v, said %s", r.box.files, r.said())
	}
}
