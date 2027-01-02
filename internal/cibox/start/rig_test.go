package start_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

const (
	liveName   = "example-factory"
	trialName  = "factory-trial-t1"
	boxIP      = "100.64.0.7"
	otherIP    = "100.64.0.99"
	poolSecret = "sentinel-pool-key"
	logSecret  = "sentinel-log-key"
	appKeyText = "sentinel-app-key\n"
	deployText = "sentinel-deploy-key\n"
	tsAuthKey  = "tskey-auth-sentinel"
	// launcherSum stands for the pinned launcher's sha256.
	launcherSum = "0123abc"
)

// call is one thing the fake world was asked to do.
type call struct{ kind, arg string }

// world is the outside of a start, built for a test: DigitalOcean, the tailnet, the box over ssh, and this computer's folders.
type world struct {
	t          *testing.T
	box        *cibox.Box
	root, home string
	liveDir    string
	trialDir   string
	values     map[string]string
	out        bytes.Buffer
	now        time.Time

	mu       sync.Mutex
	calls    []call
	droplets []cloud.Droplet
	nextID   int64
	fws      []cloud.Firewall
	// failures
	createErr, deleteDropletErr error
	keyErr                      error
	sshKeys                     any  // the newest create call's
	createAlsoMakes             bool // the create call fails after the Droplet was made
	neverActive                 bool
	peerAfter                   int // tailnet polls before the box is on it (0: at once)
	polls                       int
	cancel                      context.CancelFunc
	cancelOn                    string // cancel the start's context when an ssh command holds this
	boxFiles                    map[string][]byte
	boxModes                    map[string]string
	commands                    []string
	inputs                      []string
	failCommand                 map[string]remote.Result // a command holding the key fails as said
	failInput                   map[string]remote.Result // as failCommand, for what a command is given to read
	settingsThere               bool
	centralServes               bool // the central Droplet a product box asks was started with --serve
	own                         computers.Computer
	tailErr                     error
	joinsAs                     string // the first label of a Droplet machine's tailnet name, where it is not its own
	appLogin                    string
	liveLogin                   string // the live folder's pool login names this tailnet address
	listErr                     error
	tcpOpen                     bool
	devPodCalls                 int
	regionMs                    map[string]time.Duration
	extraPeers                  []tailnet.Peer
	ips                         map[string]string            // a Droplet's tailnet address where it is not boxIP
	files                       map[string]map[string][]byte // by address: what `cat` reads there, and what was written
	answers                     func(ip string) bool         // whether the job service at ip answers; nil: it does
	onSSH                       func(ip, command string) error
	hangs                       func(ip, command string) bool // whether ssh hangs there until its call's own context ends
	listFailedProvider          bool
}

// newWorld is a computer with a box file and not one file of a product's.
func newWorld(t *testing.T) *world {
	t.Helper()
	b := boxtest.Central(t)
	w := &world{t: t, box: b, root: b.Root, home: t.TempDir(), now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), nextID: 4000,
		ips: map[string]string{}, files: map[string]map[string][]byte{}, boxFiles: map[string][]byte{}, boxModes: map[string]string{}, failCommand: map[string]remote.Result{}, failInput: map[string]remote.Result{}, tcpOpen: true, appLogin: "example-bot[bot]",
		regionMs: map[string]time.Duration{"ams3": 40 * time.Millisecond, "nyc1": 90 * time.Millisecond, "fra1": 25 * time.Millisecond}}
	w.liveDir, w.trialDir = filepath.Join(w.home, "creds"), filepath.Join(w.home, "creds", "trials", trialName)
	w.write(w.deployKey(), deployText)
	w.write(filepath.Join(w.home, "app.pem"), appKeyText)
	w.values = map[string]string{"RUNPOD_API_KEY_FOR_POOL": poolSecret, "CI_STORE_WRITE_SECRET": logSecret, "APP_KEY_FILE": filepath.Join(w.home, "app.pem"), "APP_CLIENT_ID": "id-1", "PAGES_READER": "reader@example.test"}
	own, err := computers.MakeKeys(w.liveDir, "this-one")
	if err != nil {
		t.Fatal(err)
	}
	w.own = own
	w.listed()
	return w
}

// listed writes the list beside the box file: this computer, and others.
func (w *world) listed(others ...computers.Computer) string {
	w.t.Helper()
	text, err := append(computers.List{w.own}, others...).Text()
	if err != nil {
		w.t.Fatal(err)
	}
	w.write(filepath.Join(w.root, computers.FileName), text)
	return text
}

// productUp has the box file's product box up and answering, so a live start gives it its logins and builds nothing more.
func (w *world) productUp() {
	w.droplets = append(w.droplets, cloud.Droplet{ID: 5, Name: productBox, Status: "active"})
}

func (w *world) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) record(kind, arg string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, call{kind, arg})
}

func (w *world) callsOf(kind string) []string {
	var out []string
	for _, c := range w.calls {
		if c.kind == kind {
			out = append(out, c.arg)
		}
	}
	return out
}

// mutating are the calls that create or delete.
var mutating = map[string]bool{"EnsureTag": true, "CreateFirewall": true, "CreateDroplet": true, "DeleteDroplet": true, "DeleteFirewall": true}

func (w *world) mutations() []call {
	var out []call
	for _, c := range w.calls {
		if mutating[c.kind] {
			out = append(out, c)
		}
	}
	return out
}

func (w *world) deps() start.Deps {
	return start.Deps{
		Box: w.box, Values: valuesOf(w.values), Cloud: (*fakeCloud)(w), Tailscale: fakeTailscale{}, Tailnet: (*fakeTailnet)(w), SSH: (*fakeSSH)(w),
		Pool:       func(folder string) status.Pool { return fakePool{w: w, folder: folder} },
		LiveFolder: w.liveDir, Folder: w.liveDir, Home: w.home,
		AppLogin:  func(context.Context, string, string) (string, error) { return w.appLogin, nil },
		Preflight: func(context.Context) error { return nil },
		Launcher:  func() (string, string, error) { return "https://example.test/fomo-linux-amd64", launcherSum, nil },
		RoundTrip: func(_ context.Context, host string) (time.Duration, bool) {
			d, ok := w.regionMs[strings.TrimSuffix(host, ".digitaloceanspaces.com")]
			return d, ok
		},
		TCP: func(context.Context, string, int) bool { return w.tcpOpen },
		DevPodSettings: func(context.Context, string) (string, error) {
			w.devPodCalls++
			return "dev.toml", nil
		},
		Sleep: func(ctx context.Context, d time.Duration) error { w.now = w.now.Add(d); return ctx.Err() },
		Now:   func() time.Time { return w.now },
		Out:   &w.out,
	}
}

// failProvisioning has the script that provisions the box end as result says.
func (w *world) failProvisioning(result remote.Result) {
	w.failInput["ci-box provision"] = result
}

// deployKey is this computer's copy of the box's deploy key.
func (w *world) deployKey() string {
	return filepath.Join(w.home, filepath.FromSlash(w.box.PC.DeployKeyFile))
}

// trial makes the world a trial box's: its own folder and name.
func (w *world) trial() (start.Deps, start.Options) {
	d := w.deps()
	d.Folder = w.trialDir
	return d, start.Options{Name: trialName}
}

func (w *world) run(d start.Deps, o start.Options) error {
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	defer cancel()
	return start.Run(ctx, d, o)
}

type valuesOf map[string]string

func (v valuesOf) Get(name string) string { return v[name] }

type fakeCloud world

func (c *fakeCloud) w() *world { return (*world)(c) }

func (c *fakeCloud) Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.w().record("Droplets", tag)
	var out []cloud.Droplet
	for _, d := range c.droplets {
		if d.Name == tag {
			out = append(out, d)
		}
	}
	return out, nil
}

func (c *fakeCloud) Droplet(_ context.Context, id int64) (cloud.Droplet, error) {
	c.w().record("Droplet", fmt.Sprint(id))
	for _, d := range c.droplets {
		if d.ID == id {
			if c.neverActive {
				d.Status = "new"
			}
			return d, nil
		}
	}
	return cloud.Droplet{}, errors.New("no such droplet")
}

func (c *fakeCloud) EnsureKey(context.Context) (int64, error) {
	c.w().record("EnsureKey", "")
	return 77, c.keyErr
}

func (c *fakeCloud) CreateDroplet(_ context.Context, body any) (cloud.Droplet, error) {
	m := body.(map[string]any)
	c.w().record("CreateDroplet", m["name"].(string))
	c.sshKeys = m["ssh_keys"]
	if c.createErr != nil && !c.createAlsoMakes {
		return cloud.Droplet{}, c.createErr
	}
	c.nextID++
	d := cloud.Droplet{ID: c.nextID, Name: m["name"].(string), Status: "active", SizeSlug: m["size"].(string)}
	c.droplets = append(c.droplets, d)
	if c.createErr != nil {
		return cloud.Droplet{}, c.createErr
	}
	c.w().inputs = append(c.w().inputs, m["user_data"].(string))
	return d, nil
}

func (c *fakeCloud) DeleteDroplet(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.w().record("DeleteDroplet", fmt.Sprint(id))
	if c.deleteDropletErr != nil {
		return c.deleteDropletErr
	}
	for i, d := range c.droplets {
		if d.ID == id {
			c.droplets = append(c.droplets[:i], c.droplets[i+1:]...)
			break
		}
	}
	return nil
}

func (c *fakeCloud) EnsureTag(_ context.Context, name string) error {
	c.w().record("EnsureTag", name)
	return nil
}

func (c *fakeCloud) Firewalls(ctx context.Context, name string) ([]cloud.Firewall, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.w().record("Firewalls", name)
	var out []cloud.Firewall
	for _, f := range c.fws {
		if f.Name == name {
			out = append(out, f)
		}
	}
	return out, nil
}

func (c *fakeCloud) CreateFirewall(_ context.Context, body any) (cloud.Firewall, error) {
	name := body.(map[string]any)["name"].(string)
	c.w().record("CreateFirewall", name)
	f := cloud.Firewall{ID: "fw-" + name, Name: name}
	c.fws = append(c.fws, f)
	return f, nil
}

func (c *fakeCloud) DeleteFirewall(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.w().record("DeleteFirewall", id)
	for i, f := range c.fws {
		if f.ID == id {
			c.fws = append(c.fws[:i], c.fws[i+1:]...)
			break
		}
	}
	return nil
}

func (c *fakeCloud) Size(context.Context, string) (cloud.Size, error) {
	return cloud.Size{PriceHourly: 0.00893, Regions: []string{"ams3", "nyc1", "fra1", "sgp1"}}, nil
}

func (c *fakeCloud) Regions(context.Context) ([]cloud.Region, error) {
	return []cloud.Region{{Slug: "ams3", Available: true}, {Slug: "nyc1", Available: true}, {Slug: "fra1", Available: true}, {Slug: "sgp1", Available: false}}, nil
}

type fakeTailscale struct{}

func (fakeTailscale) Token(context.Context) (tsauth.Token, error) {
	return tsauth.Token{Access: "access", Tags: []string{"tag:example-factory"}}, nil
}

func (fakeTailscale) NewKeyWith(context.Context, tsauth.Token, string, string, time.Duration) (string, error) {
	return tsAuthKey, nil
}

type fakeTailnet world

func (n *fakeTailnet) Status(context.Context) (tailnet.Status, error) {
	if n.tailErr != nil {
		return tailnet.Status{}, n.tailErr
	}
	n.polls++
	peers := map[string]tailnet.Peer{}
	if n.polls > n.peerAfter {
		for _, d := range n.droplets {
			ip := boxIP
			if other := n.ips[d.Name]; other != "" {
				ip = other
			}
			peers[d.Name] = tailnet.Peer{HostName: d.Name, DNSName: cmp.Or(n.joinsAs, d.Name) + ".tail.test.", Online: true, TailscaleIPs: []string{ip}}
		}
	}
	for i, p := range n.extraPeers {
		peers[fmt.Sprint("x", i)] = p
	}
	return tailnet.Status{Peer: peers}, nil
}

type fakePool struct {
	w      *world
	folder string
}

func (p fakePool) Login() (string, bool) {
	if p.folder == p.w.liveDir && p.w.liveLogin != "" {
		return p.w.liveLogin, true
	}
	return "", false
}

func (p fakePool) List(context.Context) (pool.ListReply, error) {
	if p.w.listErr != nil {
		return pool.ListReply{}, p.w.listErr
	}
	reply := pool.ListReply{}
	if p.w.listFailedProvider {
		reply.FailedProviders = []pool.FailedProvider{{Provider: "one", Error: "no answer"}}
	}
	return reply, nil
}

type fakeSSH world

var (
	targetOf = regexp.MustCompile(`mv -f \S+\.\$\$ (\S+); \}`)
	modeOf   = regexp.MustCompile(`chmod ([0-7]+) `)
)

func (s *fakeSSH) Run(ctx context.Context, ip, command string, stdin []byte, _ time.Duration) (remote.Result, error) {
	w := (*world)(s)
	w.mu.Lock()
	w.commands = append(w.commands, ip+" "+command)
	w.inputs = append(w.inputs, string(stdin))
	w.mu.Unlock()
	w.record("ssh", ip)
	if w.cancelOn == "" && ctx.Err() != nil {
		return remote.Result{}, ctx.Err()
	}
	if w.cancelOn != "" && (strings.Contains(command, w.cancelOn) || strings.Contains(string(stdin), w.cancelOn)) {
		w.cancel()
		return remote.Result{}, context.Canceled
	}
	if w.hangs != nil && w.hangs(ip, command) {
		<-ctx.Done()
		return remote.Result{}, ctx.Err()
	}
	if w.onSSH != nil {
		if err := w.onSSH(ip, command); err != nil {
			return remote.Result{}, err
		}
	}
	for key, res := range w.failCommand {
		if strings.Contains(command, key) {
			return res, nil
		}
	}
	for key, res := range w.failInput {
		if strings.Contains(string(stdin), key) {
			return res, nil
		}
	}
	switch {
	case strings.Contains(command, "mv -f"):
		path := strings.Trim(targetOf.FindStringSubmatch(command)[1], "'")
		w.boxFiles[path] = stdin
		w.put(ip, path, stdin)
		w.boxModes[path] = modeOf.FindStringSubmatch(command)[1]
		return remote.Result{}, nil
	case strings.HasPrefix(command, "REF="):
		ref := strings.Trim(strings.TrimPrefix(strings.Fields(command)[0], "REF="), "'")
		return remote.Result{Output: "noise\nbox cloned: abc1234 on " + ref + "\n"}, nil
	case strings.HasPrefix(command, "test -e") && strings.Contains(command, cibox.ServingMark):
		return remote.Result{Code: map[bool]int{true: 0, false: 1}[w.centralServes]}, nil
	case strings.HasPrefix(command, "test -e") && strings.HasSuffix(command, "settings.env"):
		return remote.Result{Code: map[bool]int{true: 0, false: 1}[w.settingsThere]}, nil
	case strings.HasPrefix(command, "test -e"):
		return remote.Result{}, nil
	case strings.Contains(string(stdin), "ssh-keygen"):
		return remote.Result{Output: "ssh-ed25519 AAAAagent pool-agent\n"}, nil
	case strings.Contains(command, "job-runner") && strings.Contains(command, " list "):
		if w.answers != nil && !w.answers(ip) {
			return remote.Result{Code: 1, Output: "no answer"}, nil
		}
		return remote.Result{Output: `{"v":1,"ok":true,"jobs":[]}`}, nil
	case strings.HasPrefix(command, "cat "):
		if data, ok := w.files[ip][strings.TrimPrefix(command, "cat ")]; ok {
			return remote.Result{Output: string(data)}, nil
		}
		return remote.Result{Output: "login of " + strings.TrimPrefix(command, "cat ")}, nil
	}
	return remote.Result{}, nil
}

// put is a file at the address ip.
func (w *world) put(ip, path string, data []byte) {
	if w.files[ip] == nil {
		w.files[ip] = map[string][]byte{}
	}
	w.files[ip][path] = data
}

func (w *world) said() string { return w.out.String() }

func peerAt(name, ip string) tailnet.Peer {
	return tailnet.Peer{HostName: name, DNSName: name + ".tail.test.", Online: true, TailscaleIPs: []string{ip}}
}
