package stop_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const (
	liveName  = "example-factory"
	trialName = "factory-trial-t1"
	liveIP    = "100.64.0.7"
	trialIP   = "100.64.0.8"
)

// login is this computer's saved pool login in one credentials folder.
type login struct {
	host, pod, landing string
	listErr            error
	devPods            []string
}

// world is the outside of a stop, built for a test: DigitalOcean, the tailnet, the box over ssh, and this computer's folders. events is every call that
// changes something, in order.
type world struct {
	t        *testing.T
	home     string
	now      time.Time
	out      bytes.Buffer
	events   []string
	droplets []cloud.Droplet
	fws      []cloud.Firewall

	landings      []string // the box's answers to "is a landing running": idle, running, unknown; the last repeats
	jobsRunning   []string
	jobsEndAfter  int // job list polls before the jobs are gone
	jobsPolls     int
	jobsDeaf      bool
	jobsOff       bool // a product box's job service is not running
	sshDown       bool
	unpinned      error
	poolStopCode  int
	sweepErr      error
	sweepRemoved  []string
	logins        map[string]*login
	onSleep       func()
	deleteDropErr error
	boxDNS        string         // the Droplets' machines' tailnet name, where it is not their own
	offTailnet    bool           // no Droplet's machine is on the tailnet
	others        []tailnet.Peer // machines beside the Droplets'
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, home: t.TempDir(), now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), landings: []string{"idle"},
		logins: map[string]*login{}, sweepRemoved: []string{"factory-review-1"}}
	w.droplets = []cloud.Droplet{w.droplet(liveName, 4001)}
	w.fws = []cloud.Firewall{{ID: "fw-" + liveName, Name: liveName}}
	return w
}

func (w *world) droplet(name string, id int64) cloud.Droplet {
	return cloud.Droplet{ID: id, Name: name, SizeSlug: "s-1vcpu-1gb", CreatedAt: w.now.Add(-90 * time.Minute).Format(time.RFC3339)}
}

func (w *world) live() string  { return filepath.Join(w.home, "creds") }
func (w *world) trial() string { return filepath.Join(w.home, "creds", "trials", trialName) }

// ownLogin saves the live box's logins in its folder, and a trial's in its own.
func (w *world) ownLogins() {
	w.logins[w.live()] = &login{host: liveIP, pod: "factory-review-", landing: "factory-ci-"}
	w.logins[w.trial()] = &login{host: trialIP, pod: "factory-trialpods-t1-", landing: "factory-trialci-t1-"}
}

func (w *world) event(format string, a ...any) {
	w.events = append(w.events, fmt.Sprintf(format, a...))
}

func (w *world) deps(folder string) stop.Deps {
	box := boxtest.Central(w.t)
	return stop.Deps{
		Box: box, Cloud: (*fakeCloud)(w), Tailnet: (*fakeTailnet)(w), SSH: (*fakeSSH)(w),
		Pool:     func(f string) stop.Pool { return fakePool{w: w, folder: f} },
		Folder:   folder,
		Template: box.PoolTemplate,
		Pinned:   func() error { return w.unpinned },
		Sleep: func(ctx context.Context, d time.Duration) error {
			w.now = w.now.Add(d)
			if w.onSleep != nil {
				w.onSleep()
			}
			return ctx.Err()
		},
		Now: func() time.Time { return w.now },
		Out: &w.out,
	}
}

func (w *world) stop(folder string, o stop.Options) error {
	return stop.Run(context.Background(), w.deps(folder), o)
}

func (w *world) said() string { return w.out.String() }

// eventsIn is whether the events hold the wanted ones in that order.
func (w *world) eventsIn(want ...string) bool {
	i := 0
	for _, e := range w.events {
		if i < len(want) && e == want[i] {
			i++
		}
	}
	return i == len(want)
}

func (w *world) has(event string) bool {
	for _, e := range w.events {
		if e == event {
			return true
		}
	}
	return false
}

type fakeCloud world

func (c *fakeCloud) Droplets(_ context.Context, name string) ([]cloud.Droplet, error) {
	var out []cloud.Droplet
	for _, d := range c.droplets {
		if d.Name == name {
			out = append(out, d)
		}
	}
	return out, nil
}

func (c *fakeCloud) DeleteDroplet(_ context.Context, id int64) error {
	if c.deleteDropErr != nil {
		return c.deleteDropErr
	}
	(*world)(c).event("delete-droplet %d", id)
	for i, d := range c.droplets {
		if d.ID == id {
			c.droplets = append(c.droplets[:i], c.droplets[i+1:]...)
			break
		}
	}
	return nil
}

func (c *fakeCloud) Firewalls(_ context.Context, name string) ([]cloud.Firewall, error) {
	var out []cloud.Firewall
	for _, f := range c.fws {
		if f.Name == name {
			out = append(out, f)
		}
	}
	return out, nil
}

func (c *fakeCloud) DeleteFirewall(_ context.Context, id string) error {
	(*world)(c).event("delete-firewall %s", id)
	for i, f := range c.fws {
		if f.ID == id {
			c.fws = append(c.fws[:i], c.fws[i+1:]...)
			break
		}
	}
	return nil
}

func (c *fakeCloud) Size(context.Context, string) (cloud.Size, error) {
	return cloud.Size{PriceHourly: 0.00893}, nil
}

type fakeTailnet world

func (n *fakeTailnet) Status(context.Context) (tailnet.Status, error) {
	peers := map[string]tailnet.Peer{}
	for _, d := range n.droplets {
		ip := liveIP
		if strings.Contains(d.Name, "-trial-") {
			ip = trialIP
		}
		if !n.offTailnet {
			peers[d.Name] = tailnet.Peer{HostName: d.Name, DNSName: cmp.Or(n.boxDNS, d.Name+".tail.test."), Online: true, TailscaleIPs: []string{ip}}
		}
	}
	for i, p := range n.others {
		peers[fmt.Sprint("x", i)] = p
	}
	return tailnet.Status{Peer: peers}, nil
}

type fakeSSH world

func (s *fakeSSH) Run(_ context.Context, ip, command string, _ []byte, _ time.Duration) (remote.Result, error) {
	w := (*world)(s)
	if w.sshDown {
		return remote.Result{}, errors.New("ssh did not finish")
	}
	switch {
	case command == "systemctl is-active factory-jobs":
		if w.jobsOff {
			return remote.Result{Code: 3, Output: "inactive\n"}, nil
		}
		return remote.Result{Output: "active\n"}, nil
	case strings.HasPrefix(command, "pgrep"):
		w.event("landing-asked %s", ip)
		state := w.landings[0]
		if len(w.landings) > 1 {
			w.landings = w.landings[1:]
		}
		switch state {
		case "running":
			return remote.Result{Output: "4242 /usr/local/bin/landing test --dir /srv/box\n"}, nil
		case "unknown":
			return remote.Result{Code: 255}, nil
		}
		return remote.Result{Code: 1}, nil
	case strings.Contains(command, "touch "):
		w.event("stop-file")
		return remote.Result{Output: "STOP-REQUEST-MADE\n"}, nil
	case strings.HasPrefix(command, "rm -f "):
		w.event("stop-file-removed")
	case strings.Contains(command, "job-runner") && strings.Contains(command, " stop "):
		w.event("jobs-stop")
		if w.jobsDeaf {
			return remote.Result{Output: "garbage"}, nil
		}
		return remote.Result{Output: w.jobsReply(w.jobsRunning)}, nil
	case strings.Contains(command, "job-runner") && strings.Contains(command, " list "):
		if w.jobsDeaf {
			return remote.Result{Code: 1}, nil
		}
		running := w.jobsRunning
		if w.has("jobs-stop") {
			w.jobsPolls++
			if w.jobsPolls > w.jobsEndAfter {
				running = nil
			}
		}
		return remote.Result{Output: w.jobsReply(running)}, nil
	case command == "systemctl stop factory-pool":
		w.event("pool-stop")
		return remote.Result{Code: w.poolStopCode, Output: "Failed to stop factory-pool.service"}, nil
	case command == "systemctl stop factory-cistore":
		w.event("cistore-stop")
	case strings.HasPrefix(command, "systemctl stop factory-"):
		w.event("%s", command)
	case command == "tailscale logout":
		w.event("logout")
	}
	return remote.Result{}, nil
}

func (w *world) jobsReply(running []string) string {
	reply := jobs.Reply{V: 1, OK: true}
	for _, id := range running {
		reply.Jobs = append(reply.Jobs, jobs.Job{ID: id, State: jobs.StateRunning})
	}
	data, _ := json.Marshal(reply)
	return "noise\n" + string(data) + "\n"
}

type fakePool struct {
	w      *world
	folder string
}

func (p fakePool) Login() (string, bool) {
	if l, ok := p.w.logins[p.folder]; ok {
		return l.host, true
	}
	return "", false
}

func (p fakePool) List(context.Context) (pool.ListReply, error) {
	l := p.w.logins[p.folder]
	if l.listErr != nil {
		return pool.ListReply{}, l.listErr
	}
	reply := pool.ListReply{}
	for _, n := range l.devPods {
		reply.Pods = append(reply.Pods, pool.PodView{Name: n, Kind: pool.KindDev})
	}
	return reply, nil
}

func (p fakePool) Prefixes() (string, string, error) {
	l := p.w.logins[p.folder]
	return l.pod, l.landing, nil
}

func (p fakePool) Sweep(_ context.Context, landing string, reserve int) ([]string, error) {
	p.w.event("sweep %s", filepath.ToSlash(strings.TrimPrefix(p.folder, p.w.home))) // the folder below home, written with "/" on every system
	if p.w.logins[p.folder].landing == "" {
		p.w.event("sweep %s landing %s reserve %d", filepath.ToSlash(strings.TrimPrefix(p.folder, p.w.home)), landing, reserve)
	}
	return p.w.sweepRemoved, p.w.sweepErr
}

// trialFolder makes the trial's folder with some of its logins in it.
func (w *world) trialFolder() {
	w.t.Helper()
	for _, name := range []string{"agent.json", "pod-pool.toml"} {
		if err := os.MkdirAll(w.trial(), 0o700); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.trial(), name), []byte("x"), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
}
