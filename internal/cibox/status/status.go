// Package status is `ci-box status`: what the Droplet is and what is on it, one line each, as the Services Monitor and the
// owner read them. The outside calls (DigitalOcean, the tailnet, ssh, the log store, the pool) are interfaces, so every
// line is tested from built inputs. A line that names a command names `ci-box`.
package status

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// callLimit is one ssh call's time.
const callLimit = time.Minute

// Cloud is the part of DigitalOcean a status reads.
type Cloud interface {
	Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error)
	Size(ctx context.Context, slug string) (cloud.Size, error)
}

// Sweeps reads a schedule's records, newest first, below a product's place in the log store ("." is its root); an error
// means the log store could not be read.
type Sweeps interface {
	Records(ctx context.Context, place, name string) ([]schedule.Record, error)
}

// Pool is this computer's login to the box's pool.
type Pool interface {
	// Login is the tailnet address of the box this computer's pool logins belong to; ok is false when there is none.
	Login() (host string, ok bool)
	// List is the pool's pods; an error means it did not answer.
	List(ctx context.Context) (pool.ListReply, error)
}

// Deps is everything outside the decisions of status.
type Deps struct {
	Box     *cibox.Box
	Cloud   Cloud
	Tailnet tailnet.Reader
	SSH     remote.Runner
	Sweeps  Sweeps
	Pool    Pool
	// TCP says whether the box's broker answers on the tailnet.
	TCP func(ctx context.Context, ip string, port int) bool
	// LinksHost is the tailnet name the pages' links use, "" when it is not known.
	LinksHost func() string
	Now       func() time.Time
	Out       io.Writer
	// Serving is that the trial asked about was started to serve: its daemon lands, so its lines are a live box's.
	Serving bool
	// CommandName is the command the lines name: `ci-box`.
	CommandName string
}

type lines struct{ out io.Writer }

func (l lines) say(format string, a ...any) { fmt.Fprintf(l.out, format+"\n", a...) }

// Run prints the status of the box named name, in today's lines and today's order; a live central Droplet's product
// boxes follow them. An error is DigitalOcean's, or the
// tailnet's, not answering.
func Run(ctx context.Context, d Deps, name string) error {
	say := lines{d.Out}.say
	live := name == d.Box.Droplet.Name
	none := "down"
	if d.Box.Product != nil && live {
		none = d.offWords(name)
	}
	up, err := d.dropletLine(ctx, name, name, none, say)
	if err != nil {
		return err
	}
	if up {
		if err := d.boxLines(ctx, name, live, say); err != nil {
			return err
		}
	}
	if live && d.Box.Central != nil {
		return d.productBoxLines(ctx, say)
	}
	return nil
}

// dropletLine says whether the Droplet tagged name is up, naming it label; with no Droplet it says none.
func (d Deps) dropletLine(ctx context.Context, name, label, none string, say func(string, ...any)) (up bool, err error) {
	found, err := d.Cloud.Droplets(ctx, name)
	if err != nil {
		return false, err
	}
	if len(found) == 0 {
		say("%s: %s", label, none)
		return false, nil
	}
	droplet := found[0]
	size, err := d.Cloud.Size(ctx, droplet.SizeSlug)
	if err != nil {
		return false, err
	}
	say("%s", DropletLine(label, droplet, size.PriceHourly, d.Now()))
	return true, nil
}

// boxLines are what is on the box that is up, asked over the tailnet.
func (d Deps) boxLines(ctx context.Context, name string, live bool, say func(string, ...any)) error {
	tail, err := d.Tailnet.Status(ctx)
	if err != nil {
		return err
	}
	peer, ok := tail.Find(name)
	if !ok {
		return nil
	}
	ip := peer.IP
	if d.Box.Product != nil {
		d.onProductBox(ctx, ip, say)
		return nil
	}
	if d.Serving {
		say("%s", servesLine(d.Box.Central))
	}
	if live || d.Serving {
		say("%s", ToolingLine(readTools(ctx, d, ip)))
		d.productSweepLines(ctx, ip, say)
	}
	for _, line := range d.cistoreLines(ctx, ip) {
		say("%s", line)
	}
	say("%s", d.jobsLine(ctx, ip))
	say("%s", d.swapLine(ctx, ip))
	for _, line := range d.poolLines(ctx, tail, ip) {
		say("%s", line)
	}
	if live && d.Box.Pages != nil {
		say("%s", d.pagesLine(ctx, ip, peer.DNS))
	}
	return nil
}

// servesLine is what a serving trial's daemon does, to whom.
func servesLine(f *cibox.BoxFile) string {
	var lands, reviews []string
	for _, p := range f.Products {
		lands = append(lands, p.Repo)
	}
	for _, r := range f.Review.Repos {
		reviews = append(reviews, r.Name)
	}
	return fmt.Sprintf("serves: its daemon lands %s and answers reviews for %s", strings.Join(lands, ", "), strings.Join(reviews, ", "))
}

// ask runs a command on the box; ok is false when ssh could not run it or it did not end with 0.
func (d Deps) ask(ctx context.Context, ip, command string, stdin []byte) (out string, ok bool) {
	res, err := d.SSH.Run(ctx, ip, command, stdin, callLimit)
	return res.Output, err == nil && res.Code == 0
}

// DropletLine is `<name>: up (<status>), <size> in <region>, since <created>, up <time>, cost so far $<cost> ($<price> an hour)`.
func DropletLine(name string, d cloud.Droplet, price float64, now time.Time) string {
	up := Uptime(d.CreatedAt, now)
	return fmt.Sprintf("%s: up (%s), %s in %s, since %s, up %s, cost so far $%.4f ($%s an hour)",
		name, d.Status, d.SizeSlug, d.Region.Slug, d.CreatedAt, Words(up), up.Hours()*price, PriceText(price))
}

// PriceText is a price as the Python's float printed it: the shortest text that reads back, with ".0" for a whole number.
func PriceText(p float64) string {
	text := strconv.FormatFloat(p, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

// Uptime is how long a Droplet made at created has been up at now; a clock behind it, or a time that cannot be read, is none.
func Uptime(created string, now time.Time) time.Duration {
	t, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return 0
	}
	return max(0, now.Sub(t))
}

// Words is a duration as `1 h 30 min` or `2 min 05 s`.
func Words(d time.Duration) string {
	seconds := int64(d.Seconds())
	minutes := seconds / 60
	if minutes >= 60 {
		return fmt.Sprintf("%d h %02d min", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min %02d s", minutes, seconds%60)
}
