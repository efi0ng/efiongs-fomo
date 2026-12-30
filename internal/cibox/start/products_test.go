package start_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
)

const (
	centralName = "example-factory"
	otherBox    = "example-other"
	otherBoxIP  = "100.64.0.8"
	startJobs   = "systemctl start factory-jobs"
)

// twoBoxes is a computer whose box file has two products and no central Droplet yet. The first one's box is still up
// from before; the second has no Droplet.
func twoBoxes(t *testing.T) *upBox {
	t.Helper()
	w := newWorld(t)
	second := w.box.Central.Products[0]
	second.Repo, second.Box, second.Tag, second.DeployKey, second.LogPrefix = "acme/other", otherBox, "tag:example-other", ".ssh/other_deploy", "other"
	w.box.Central.Products = append(w.box.Central.Products, second)
	w.write(filepath.Join(w.home, ".ssh", "other_deploy"), deployText)
	w.ips = map[string]string{centralName: otherIP, otherBox: otherBoxIP}
	d := w.deps()
	d.Product = func(context.Context, start.ProductQuery) (start.ProductSource, error) {
		return productSource(boxtest.ProductSettings), nil
	}
	return lockedOut(t, w, d)
}

// fail has ssh to the box at ip fail on the command that holds part.
func (b *upBox) fail(ip, part string) {
	then := b.w.onSSH
	b.w.onSSH = func(at, command string) error {
		if at == ip && strings.Contains(command, part) {
			return errors.New("ssh could not be run")
		}
		return then(at, command)
	}
}

func names(w *world) []string {
	var out []string
	for _, d := range w.droplets {
		out = append(out, d.Name)
	}
	slices.Sort(out)
	return out
}

// A central Droplet's live start gives an up product box its logins and leaves a box with no Droplet off. An up one that
// fails neither stops the next nor takes the central Droplet down, and is named with the command to run.
func TestACentralStartRefreshesTheBoxesThatAreUpAndLeavesAnOffOneOff(t *testing.T) {
	const first, second = "the product box example-product: ", "the product box example-other: "
	const off = "example-other is off (it has no Droplet): `ci-box start --product example-other` starts it"
	for name, c := range map[string]struct {
		arrange   func(*upBox)
		want      []string // in the error; none is a start that succeeds
		droplets  []string
		refreshed bool
		off       bool
	}{
		"one up, one off": {func(*upBox) {}, nil, []string{centralName, productBox}, true, true},
		"the up one fails beside one that is off": {func(b *upBox) { b.fail(boxIP, provisionIt) },
			[]string{first, "ci-box start --product example-product"}, []string{centralName, productBox}, false, true},
		"both up ones fail": {func(b *upBox) {
			b.w.droplets = append(b.w.droplets, cloud.Droplet{ID: 89, Name: otherBox, Status: "off"})
			b.fail(boxIP, provisionIt)
		}, []string{first, "ci-box start --product example-product", second, "ci-box start --product example-other"}, []string{centralName, otherBox, productBox}, false, false},
	} {
		b := twoBoxes(t)
		c.arrange(b)
		err := b.w.run(b.d, start.Options{})
		if len(c.want) == 0 && err != nil || len(c.want) != 0 && (err == nil || !strings.Contains(err.Error(), "the central Droplet was started, but")) {
			t.Fatalf("%s: %v\n%s", name, err, b.w.said())
		}
		for _, want := range c.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %q is not in: %v", name, want, err)
			}
		}
		said := b.w.said()
		if strings.Contains(said, off) != c.off || c.off && err != nil && strings.Contains(err.Error(), second) {
			t.Errorf("%s: off said wrongly: %v\n%s", name, err, said)
		}
		if got := names(b.w); !slices.Equal(got, c.droplets) || b.answering != c.refreshed || slices.Contains(b.w.callsOf("CreateDroplet"), otherBox) {
			t.Errorf("%s: Droplets %v, refreshed %v\n%s", name, got, b.answering, said)
		}
		if ready, line := strings.Index(said, "box ready: "), strings.Index(said, cibox.ProductBoxesLine); ready < 0 || line < ready {
			t.Errorf("%s: the line is not after the central Droplet's ready one:\n%s", name, said)
		}
	}
}

// Only a live central Droplet sees to product boxes: not a trial one or one that serves.
func TestOnlyALiveCentralStartTouchesAProductBox(t *testing.T) {
	const trial = "factory-trial-t1"
	for name, o := range map[string]start.Options{
		"a trial":         {Name: trial},
		"a serving trial": {Name: trial, Serve: true},
	} {
		w := twoBoxes(t).w
		w.droplets, w.onSSH = nil, nil
		w.values["APP_CLIENT_ID"] = "id-1"
		d := w.deps()
		d.Folder = w.trialDir
		if err := w.run(d, o); err != nil {
			t.Fatal(name, err, w.said())
		}
		asked := w.callsOf("Droplets")
		if len(w.callsOf("CreateDroplet")) != 1 || slices.Contains(asked, productBox) || slices.Contains(asked, otherBox) || strings.Contains(w.said(), cibox.ProductBoxesLine) {
			t.Errorf("%s: made %v, asked of %v\n%s", name, w.callsOf("CreateDroplet"), asked, w.said())
		}
	}
}

// deadlines notes when the context of each create, delete and ask after a product box's Droplets ends.
type deadlines struct {
	start.Cloud
	creates, deletes, asks []time.Duration // left at the call; 0: no deadline
}

func left(ctx context.Context) time.Duration {
	if at, ok := ctx.Deadline(); ok {
		return time.Until(at)
	}
	return 0
}

func (c *deadlines) CreateDroplet(ctx context.Context, body any) (cloud.Droplet, error) {
	c.creates = append(c.creates, left(ctx))
	return c.Cloud.CreateDroplet(ctx, body)
}

func (c *deadlines) DeleteDroplet(ctx context.Context, id int64) error {
	c.deletes = append(c.deletes, left(ctx))
	return c.Cloud.DeleteDroplet(ctx, id)
}

func (c *deadlines) Droplets(ctx context.Context, name string) ([]cloud.Droplet, error) {
	if name != centralName {
		c.asks = append(c.asks, left(ctx))
	}
	return c.Cloud.Droplets(ctx, name)
}

// The central Droplet and every product box's refresh share one time limit, which with a clean-up fits in what the
// Monitor gives a Start. A refresh the limit cuts off destroys nothing, and the next box is not looked at.
func TestOneTimeLimitCoversEveryBoxWithRoomToCleanUp(t *testing.T) {
	monitor, err := commands.Limit("start:droplet")
	if err != nil {
		t.Fatal(err)
	}
	b := twoBoxes(t)
	cloudCalls := &deadlines{Cloud: b.d.Cloud}
	b.d.Cloud = cloudCalls
	if err := b.w.run(b.d, start.Options{}); err != nil {
		t.Fatal(err, b.w.said())
	}
	limit := cloudCalls.creates[0]
	if len(cloudCalls.asks) != 2 {
		t.Fatalf("asked after the product boxes %v", cloudCalls.asks)
	}
	for _, x := range cloudCalls.asks {
		if x <= 0 || x > limit || limit-x > 30*time.Second {
			t.Errorf("the refreshes do not share the central Droplet's limit of %v: %v", limit, cloudCalls.asks)
		}
	}
	// The clean-up is of a central Droplet that failed to start.
	b = twoBoxes(t)
	cloudCalls = &deadlines{Cloud: b.d.Cloud}
	b.d.Cloud = cloudCalls
	b.fail(otherIP, "")
	if err := b.w.run(b.d, start.Options{}); err == nil || len(cloudCalls.deletes) != 1 {
		t.Fatal("the central Droplet did not fail and go", err, cloudCalls.deletes, b.w.said())
	}
	if cleanUp := cloudCalls.deletes[0]; limit <= 0 || cleanUp <= 0 || limit+cleanUp >= monitor {
		t.Errorf("a limit of %v and a clean-up of %v do not fit in the Monitor's %v", limit, cleanUp, monitor)
	}

	// The shared limit runs out while the first product box is being refreshed.
	b = twoBoxes(t)
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	b.w.hangs = func(ip, _ string) bool { return ip == boxIP }
	err = start.Run(ctx, b.d, start.Options{})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "example-product: the start's 170 minutes ran out") ||
		!strings.Contains(err.Error(), "example-other: not looked at, the start's 170 minutes ran out") {
		t.Errorf("%v\n%s", err, b.w.said())
	}
	if got := names(b.w); !slices.Equal(got, []string{centralName, productBox}) {
		t.Errorf("Droplets left %v\n%s", got, b.w.said())
	}
}
