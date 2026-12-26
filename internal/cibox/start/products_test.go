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
	w := centralWorld(t)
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

// A central Droplet's live start gives an up product box its logins and builds a missing one. A box that fails, either
// way, does not stop the next or take the central Droplet down, and is named with the command to run.
func TestACentralStartBringsEveryProductBoxBackAndAFailedOneKeepsTheCentralDroplet(t *testing.T) {
	const first, second = "the product box example-product: ", "the product box example-other: "
	all := []string{centralName, otherBox, productBox}
	for name, c := range map[string]struct {
		arrange   func(*upBox)
		want      []string // in the error; none is a start that succeeds
		droplets  []string
		refreshed bool
	}{
		"both come back": {func(*upBox) {}, nil, all, true},
		"the up one fails": {func(b *upBox) { b.fail(boxIP, provisionIt) },
			[]string{first, "ci-box start --product example-product"}, all, false},
		"the built one fails": {func(b *upBox) { b.fail(otherBoxIP, startJobs) },
			[]string{second, "Run `ci-box start --product example-other`"}, []string{centralName, productBox}, true},
		"the built one is refused": {func(b *upBox) {
			b.d.Product = func(context.Context, start.ProductQuery) (start.ProductSource, error) {
				return start.ProductSource{}, errors.New("no answer")
			}
		}, []string{second + "it was not built, for the reason said above. Run `ci-box start --product example-other`"}, []string{centralName, productBox}, true},
		"both fail, the first one built": {func(b *upBox) {
			b.w.droplets = nil
			b.fail(boxIP, startJobs)
			b.fail(otherBoxIP, startJobs)
		}, []string{first, "ci-box start --product example-product", second, "ci-box start --product example-other"}, []string{centralName}, false},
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
		if got := names(b.w); !slices.Equal(got, c.droplets) || b.answering != c.refreshed {
			t.Errorf("%s: Droplets %v, refreshed %v\n%s", name, got, b.answering, b.w.said())
		}
		said := b.w.said()
		if ready, line := strings.Index(said, "box ready: "), strings.Index(said, cibox.ProductBoxesLine); ready < 0 || line < ready {
			t.Errorf("%s: the line is not after the central Droplet's ready one:\n%s", name, said)
		}
	}
}

// Only a box file's live central Droplet sees to product boxes: not a trial one, one that serves, or a project's one box.
func TestOnlyALiveCentralStartTouchesAProductBox(t *testing.T) {
	const trial = "factory-trial-t1"
	for name, c := range map[string]struct {
		one bool
		o   start.Options
	}{
		"a trial":         {o: start.Options{Name: trial}},
		"a serving trial": {o: start.Options{Name: trial, Serve: true}},
		"one box":         {one: true},
	} {
		w := twoBoxes(t).w
		w.droplets, w.onSSH = nil, nil
		w.values["APP_CLIENT_ID"] = "id-1"
		d := w.deps()
		if c.one {
			w = newWorld(t)
			d = w.deps()
		} else if c.o.Name != "" {
			d.Folder = w.trialDir
		}
		if err := w.run(d, c.o); err != nil {
			t.Fatal(name, err, w.said())
		}
		asked := w.callsOf("Droplets")
		if len(w.callsOf("CreateDroplet")) != 1 || slices.Contains(asked, productBox) || slices.Contains(asked, otherBox) || strings.Contains(w.said(), cibox.ProductBoxesLine) {
			t.Errorf("%s: made %v, asked of %v\n%s", name, w.callsOf("CreateDroplet"), asked, w.said())
		}
	}
}

// deadlines notes when each create's and delete's context ends.
type deadlines struct {
	start.Cloud
	creates, deletes []time.Duration // left at the call; 0: no deadline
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

// The central Droplet and every product box share one time limit, which with a clean-up fits in what the Monitor gives a
// Start. A box the limit cuts off is still destroyed, the next is not started, and the central Droplet stays.
func TestOneTimeLimitCoversEveryBoxWithRoomToCleanUp(t *testing.T) {
	monitor, err := commands.Limit("start:droplet")
	if err != nil {
		t.Fatal(err)
	}
	b := twoBoxes(t)
	b.w.droplets, b.w.answers = nil, nil // both are built
	cloudCalls := &deadlines{Cloud: b.d.Cloud}
	b.d.Cloud = cloudCalls
	b.fail(otherBoxIP, startJobs)
	if err := b.w.run(b.d, start.Options{}); err == nil {
		t.Fatal("the second box did not fail", b.w.said())
	}
	if len(cloudCalls.creates) != 3 || len(cloudCalls.deletes) != 1 {
		t.Fatalf("creates %v, deletes %v", cloudCalls.creates, cloudCalls.deletes)
	}
	limit := cloudCalls.creates[0]
	for _, x := range cloudCalls.creates {
		if x > limit || limit-x > 30*time.Second {
			t.Errorf("the creates do not share a limit: %v", cloudCalls.creates)
		}
	}
	if cleanUp := cloudCalls.deletes[0]; limit <= 0 || cleanUp <= 0 || limit+cleanUp >= monitor {
		t.Errorf("a limit of %v and a clean-up of %v do not fit in the Monitor's %v", limit, cloudCalls.deletes[0], monitor)
	}

	// The shared limit runs out while the first product box is being built.
	b = twoBoxes(t)
	b.w.droplets, b.w.answers = nil, nil
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	then := b.w.onSSH
	b.w.onSSH = func(ip, command string) error {
		if ip == boxIP && command == startJobs {
			<-ctx.Done()
			return ctx.Err()
		}
		return then(ip, command)
	}
	err = start.Run(ctx, b.d, start.Options{})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "example-product: the start's 170 minutes ran out") ||
		!strings.Contains(err.Error(), "example-other: not started, the start's 170 minutes ran out") {
		t.Errorf("%v\n%s", err, b.w.said())
	}
	if got := names(b.w); !slices.Equal(got, []string{centralName}) || !slices.Equal(b.w.callsOf("CreateDroplet"), []string{centralName, productBox}) {
		t.Errorf("Droplets left %v, made %v\n%s", got, b.w.callsOf("CreateDroplet"), b.w.said())
	}
}
