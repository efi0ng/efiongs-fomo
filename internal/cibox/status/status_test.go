package status_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

type fakeCloud struct {
	droplets []cloud.Droplet
	err      error
}

func (f fakeCloud) Droplets(context.Context, string) ([]cloud.Droplet, error) {
	return f.droplets, f.err
}
func (f fakeCloud) Size(context.Context, string) (cloud.Size, error) {
	return cloud.Size{PriceHourly: 0.00893}, nil
}

type fakeTailnet struct {
	status tailnet.Status
	err    error
}

func (f fakeTailnet) Status(context.Context) (tailnet.Status, error) { return f.status, f.err }

// fakeBox answers each ssh command by a word it holds; a command it has no answer for fails with exit 255.
type fakeBox struct {
	answers  []answer
	commands []string
}

type answer struct {
	when string // a word of the command, or of its input
	res  remote.Result
}

func (b *fakeBox) Run(_ context.Context, _, command string, stdin []byte, _ time.Duration) (remote.Result, error) {
	b.commands = append(b.commands, command+"\n"+string(stdin))
	for _, a := range b.answers {
		if strings.Contains(command+"\n"+string(stdin), a.when) {
			return a.res, nil
		}
	}
	return remote.Result{Code: 255}, nil
}

type fakeSweeps map[string][]schedule.Record

func (f fakeSweeps) Records(_ context.Context, place, name string) ([]schedule.Record, error) {
	r, ok := f[path.Join(place, name)]
	if !ok {
		return nil, errors.New("the store cannot be read")
	}
	return r, nil
}

type fakePool struct {
	host  string
	has   bool
	reply pool.ListReply
	err   error
}

func (f fakePool) Login() (string, bool)                        { return f.host, f.has }
func (f fakePool) List(context.Context) (pool.ListReply, error) { return f.reply, f.err }

const boxIP = "100.1.2.3"

func peers(name string) tailnet.Status {
	return tailnet.Status{Peer: map[string]tailnet.Peer{"a": {HostName: name, DNSName: name + ".tail1.test.", Online: true, TailscaleIPs: []string{boxIP}}}}
}

func up(name string) cloud.Droplet {
	d := cloud.Droplet{ID: 7, Name: name, Status: "active", SizeSlug: "s-1vcpu-1gb", CreatedAt: "2026-12-07T10:30:00Z"}
	d.Region.Slug = "ams3"
	return d
}

type rig struct {
	t    *testing.T
	box  *fakeBox
	deps status.Deps
	out  *bytes.Buffer
}

// newRig is a central Droplet that is up, its box file alone.
func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, box: &fakeBox{}, out: &bytes.Buffer{}}
	r.deps = status.Deps{
		Box: boxtest.Central(t), Cloud: byName{"example-factory": up("example-factory")}, Tailnet: fakeTailnet{status: peers("example-factory")}, SSH: r.box,
		Sweeps: fakeSweeps{}, Pool: fakePool{}, TCP: func(context.Context, string, int) bool { return true },
		LinksHost: func() string { return "example-factory.tail1.test" }, Now: func() time.Time { return now }, Out: r.out, CommandName: "ci-box",
	}
	return r
}

// schedulesNote is where the daemon notes the schedules it runs for the box file's product.
const schedulesNote = "/srv/factory/products/acme/project/queue/schedules.json"

func (r *rig) run(name string) []string {
	r.t.Helper()
	r.out.Reset()
	if err := status.Run(context.Background(), r.deps, name); err != nil {
		r.t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(r.out.String(), "\n"), "\n")
}

func ok(output string) remote.Result { return remote.Result{Output: output} }

func check(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// For a central Droplet that is up and answering, every line of today's status is printed in today's order: its
// product's schedules as the daemon noted them, then its product boxes.
func TestStatusPrintsEachLineOfAnUpBoxInTodaysOrder(t *testing.T) {
	r := newRig(t)
	r.deps.Sweeps = fakeSweeps{
		"full-suite": {{"result": "green", "started": "2026-12-06T03:00:00+00:00"}},
		"downloads":  {{"result": "ok", "started": "2026-12-04T03:00:00+00:00"}},
	}
	r.deps.Pool = fakePool{host: boxIP, has: true, reply: pool.ListReply{Pods: []pool.PodView{{Name: "a"}, {Name: "b", Kind: "landing"}, {Name: "d", Kind: pool.KindDev}},
		FailedProviders: []pool.FailedProvider{{Provider: "vast", Error: "no  answer\nfrom   it"}}}}
	r.box.answers = []answer{
		{"tools.json", ok(`{"commit":"abcdef0123456","package":"2.2.14"}`)},
		{schedulesNote, ok(`[{"Name":"full-suite","Days":2,"Task":"suite"},{"Name":"downloads","Days":3,"Task":"check:downloads"}]`)},
		{"is-active factory-cistore", ok("state=active\nbin=yes\nseed=yes\nnames\nPOD_OAUTH_ID\nPOD_OAUTH_SECRET\nCI_STORE_ENDPOINT\nCI_STORE_BUCKET\nCI_STORE_WRITE_KEY_ID\nCI_STORE_WRITE_SECRET\n")},
		{"job-runner", ok(`{"v":1,"ok":true,"jobs":[{"id":"audit-1","state":"running","started":"2026-12-07T09:00:00Z"},{"id":"old","state":"ended","started":"2026-12-01T09:00:00Z"}]}` + "\n")},
		{"/proc/meminfo", ok("SwapTotal:       2097148 kB\nSwapFree:        1979000 kB\n")},
		{"is-active factory-pages", ok("state=active\nkey=yes\nreader=PAGES_READER=me@example.test\napplied=me@example.test\ncloned=yes\nserved=yes\n")},
	}
	check(t, r.run("example-factory"), []string{
		"example-factory: up (active), s-1vcpu-1gb in ams3, since 2026-12-07T10:30:00Z, up 1 h 30 min, cost so far $0.0134 ($0.00893 an hour)",
		"tooling: commit abcdef0, Factory package 2.2.14",
		"full-suite (acme/project): last 2026-12-06 green, next due 2026-12-08 (when the target moves)",
		"downloads (acme/project): last 2026-12-04 ok, next due today",
		"serve: running",
		"bucket key: present",
		"jobs: audit-1 (since 2026-12-07T09:00:00Z)",
		"swap: 2.0 GB, 115 MB used",
		"broker: answers",
		"pool: answers, 2 pods, 1 dev pod; vast isn't answering (no answer from it)",
		"pages: running",
		"product box example-product (acme/project): down",
	})
}

// A central Droplet that is down says so and still lists its product boxes; one that is up but not on the tailnet asks
// the box nothing; one that half answers says what it cannot tell and no sweep line claims a period; a trial box has no
// tooling, sweep, pages or product box line.
func TestStatusSaysDownNotReachableAndHalfAnswering(t *testing.T) {
	const productDown = "product box example-product (acme/project): down"
	r := newRig(t)
	r.deps.Cloud = byName{}
	check(t, r.run("example-factory"), []string{"example-factory: down", productDown})

	r = newRig(t)
	r.deps.Tailnet = fakeTailnet{status: peers("example-factory-trial")}
	got := r.run("example-factory")
	if len(got) != 2 || !strings.HasPrefix(got[0], "example-factory: up (active)") || got[1] != productDown || len(r.box.commands) != 0 {
		t.Errorf("not reachable: %v, ssh %v", got, r.box.commands)
	}

	r = newRig(t) // the box answers nothing: every ssh call fails
	r.deps.TCP = func(context.Context, string, int) bool { return false }
	r.deps.Pool = fakePool{host: boxIP, has: true, err: errors.New("no answer")}
	got = r.run("example-factory")
	check(t, got[1:], []string{
		"tooling: not known (the daemon's tools.json could not be read)",
		"sweeps (acme/project): not known (the daemon's note of them cannot be read)",
		"serve: can't tell (no answer from the box)",
		"bucket key: can't tell (no answer from the box)",
		"jobs: can't tell (no answer from the job service)",
		"swap: can't tell (no answer from the box)",
		"broker: can't tell (no answer on the tailnet)",
		"pool: can't tell (no answer)",
		"pages: can't tell (no answer from the box)",
		productDown,
	})

	r = newRig(t) // a trial box, and logins that belong to another box
	r.deps.Tailnet = fakeTailnet{status: peers("factory-trial-abc")}
	r.deps.Cloud = byName{"factory-trial-abc": up("factory-trial-abc")}
	r.deps.Pool = fakePool{host: "100.9.9.9", has: true}
	r.deps.TCP = func(context.Context, string, int) bool {
		t.Error("the broker was probed with the other box's logins")
		return true
	}
	r.box.answers = []answer{{"/proc/meminfo", ok("SwapTotal: 0 kB\nSwapFree: 0 kB\n")}}
	got = r.run("factory-trial-abc")
	if got[len(got)-2] != "swap: none" || got[len(got)-1] != "pool: this PC's logins are for the box at 100.9.9.9; ask with --name for that box" {
		t.Errorf("trial lines: %v", got)
	}
	for _, line := range got {
		if strings.HasPrefix(line, "tooling:") || strings.HasPrefix(line, "pages:") || strings.HasPrefix(line, "product box") || strings.Contains(line, "full-suite") {
			t.Errorf("a trial box says %q", line)
		}
	}
}

// No value of a secret reaches a printed line or a command sent: the box's own answers hold values that the lines never show.
func TestNoSecretReachesAStatusLineOrACommand(t *testing.T) {
	r := newRig(t)
	r.box.answers = []answer{
		{schedulesNote, ok(`[{"Name":"full-suite","Days":2,"Task":"suite","Stray":"sentinel-setting"},{"Name":"downloads","Days":3,"Task":"check:downloads"}]`)},
		{"is-active factory-cistore", ok("state=active\nbin=yes\nseed=yes\nnames\nCI_STORE_BUCKET\nSTRAY=sentinel-value\n")},
		{"is-active factory-pages", ok("state=active\nkey=yes\nreader=PAGES_READER=not a login sentinel-reader-secret\ncloned=yes\nserved=yes\n")},
	}
	r.deps.Sweeps = fakeSweeps{"full-suite": {{"result": "refused", "reason": "x", "started": "2026-12-07T03:00:00+00:00"}}, "downloads": nil}
	lines := r.run("example-factory")
	everything := strings.Join(append(lines, r.box.commands...), "\n")
	if strings.Contains(everything, "sentinel") {
		t.Errorf("a secret reached a line or a command:\n%s", everything)
	}
	if !contains(lines, "pages: off, every request refused (PAGES_READER is not a Tailscale login: `ci-box settings set PAGES_READER=<Tailscale login>`)") {
		t.Errorf("lines %v", lines)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// newOneBoxRig is the one box, up.
func newOneBoxRig(t *testing.T) *rig {
	t.Helper()
	b := boxtest.Box(t)
	if err := os.WriteFile(filepath.Join(b.Root, "cistore.toml"), []byte("[keys]\nbucket = \"BUCKET_NAME\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.PC.CistoreConfig = "cistore.toml"
	r := newRig(t)
	r.deps.Box, r.deps.Cloud, r.deps.Tailnet = b, fakeCloud{droplets: []cloud.Droplet{up("example-ci")}}, fakeTailnet{status: peers("example-ci")}
	r.deps.LinksHost = func() string { return "example-ci.tail1.test" }
	return r
}

// A sweep's period is the one the daemon runs with (its own file), not the settings file's staged one; a period that is
// no whole number is the default and said, and a running sweep has no next due.
func TestSweepPeriodsAreTheDaemonsOwnAndAnUnusablePeriodIsTheDefaultSaid(t *testing.T) {
	r := newOneBoxRig(t)
	r.deps.Sweeps = fakeSweeps{
		"full-suite": {{"result": "running", "started": "2026-12-07T03:00:00+00:00"}},
		"downloads":  {{"result": "refused", "reason": "no job service", "started": "2026-12-07T03:00:00+00:00"}, {"result": "ok", "started": "2026-12-04T03:00:00+00:00"}},
	}
	r.box.answers = []answer{
		{"then cat /srv/box/settings.env", ok("SWEEP_SUITE_DAYS=soon\nSWEEP_CHECK_DAYS=9\n")},
		{"then cat /etc/landing/daemons/example.toml", ok("[[project]]\nrepo = \"a/b\"\n[[project.schedule]]\nname = \"downloads\"\ndays = 3\n")},
	}
	check(t, r.run("example-ci")[2:4], []string{"full-suite: off", "downloads: last 2026-12-07 refused (no job service), next due 2026-12-08"}) // the file lacks full-suite: off; 3 days, not the settings' 9

	r.box.answers[1] = answer{"then cat /etc/landing/daemons/example.toml", ok("")} // no file: the settings stand
	check(t, r.run("example-ci")[2:5], []string{"SWEEP_SUITE_DAYS='soon' is not a whole number of days; using 1.", "full-suite: running since 2026-12-07", "downloads: last 2026-12-07 refused (no job service), next due 2026-12-13"})
}
