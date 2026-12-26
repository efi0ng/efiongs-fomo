package sources

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
)

// The CI box is a DigitalOcean Droplet found by its tag, which is its name; its price is its size's.
const (
	dropletEvery = 30 * time.Second
	// boxSize is what starting it would build, so what starting it would cost while it is down.
	boxSize = "s-1vcpu-1gb"
	// ProductDropletKind begins the name of a product box's DigitalOcean reading; the box's name follows.
	ProductDropletKind = "box_droplet"
)

// Droplet is the CI box: up or down, how long, what it costs an hour and so far. Down, CostPerHour is what starting it would cost.
type Droplet struct {
	Up          bool
	UpSeconds   float64
	Place       string // size and region: "s-1vcpu-1gb · fra1"
	CostPerHour float64
	CostSoFar   *float64
	CreatedAt   time.Time // the Droplet's actual creation time, not inferred from the displayed uptime
	// Off is a Droplet that exists, and so is billed, but is powered off; PriceUnknown a product box whose size's price
	// could not be read. Only a product box's words look at them.
	Off          bool
	PriceUnknown bool
}

// Running is whether the box is there and powered on; one still being created counts.
func (d Droplet) Running() bool { return d.Up && !d.Off }

// Cloud is the part of DigitalOcean the reading asks.
type Cloud interface {
	Droplets(ctx context.Context, tag string) ([]cloud.Droplet, error)
	Size(ctx context.Context, slug string) (cloud.Size, error)
}

// ReadDroplet asks DigitalOcean for the box and the price of its size. A failure's words are the call and its status, never a key.
func ReadDroplet(do Cloud, name string, now time.Time) (Droplet, error) {
	return readDroplet(do, name, now, false)
}

// readDroplet is ReadDroplet; with priceOptional a price that cannot be read leaves only the cost unknown.
func readDroplet(do Cloud, name string, now time.Time, priceOptional bool) (Droplet, error) {
	ctx := context.Background()
	listed, err := do.Droplets(ctx, name)
	if err != nil {
		return Droplet{}, doFailure(err)
	}
	slug := boxSize
	if len(listed) > 0 {
		slug = listed[0].SizeSlug
	}
	size, err := do.Size(ctx, slug)
	unpriced := err != nil
	if unpriced && !priceOptional {
		return Droplet{}, doFailure(err)
	}
	if len(listed) == 0 {
		return Droplet{CostPerHour: size.PriceHourly, PriceUnknown: unpriced}, nil
	}
	box := listed[0]
	created, err := time.Parse(time.RFC3339Nano, box.CreatedAt)
	if err != nil {
		return Droplet{}, unavailable("DigitalOcean's creation time wasn't understood")
	}
	up := max(0, now.Sub(created).Seconds())
	read := Droplet{Up: true, Off: box.Status == "off", UpSeconds: up, Place: box.SizeSlug + " · " + box.Region.Slug, CreatedAt: created.UTC(), PriceUnknown: unpriced}
	if !unpriced {
		cost := up / 3600 * size.PriceHourly
		read.CostPerHour, read.CostSoFar = size.PriceHourly, &cost
	}
	return read, nil
}

// doFailure is DigitalOcean's refusal in plain words, with its status; the cloud package's errors carry no reply, so none holds the key.
func doFailure(err error) error {
	var failed *cloud.Error
	switch {
	case errors.As(err, &failed) && failed.Status != 0:
		return unavailableBecause(err.Error(), "DigitalOcean refused the question (%d)", failed.Status)
	case errors.As(err, &failed):
		return unavailableBecause(err.Error(), "DigitalOcean could not be reached")
	}
	return unavailableBecause(err.Error(), "DigitalOcean's answer wasn't understood")
}

// DropletSource asks DigitalOcean every 30 s. open makes the client from the key as it is now; a missing key is "can't tell", never a guess.
func DropletSource(open func() (Cloud, error), name string, now func() time.Time) Source {
	return dropletSource(open, name, now, false)
}

func dropletSource(open func() (Cloud, error), name string, now func() time.Time, priceOptional bool) Named {
	return Named{N: "droplet", L: "Droplet " + name, Do: func() (any, error) {
		do, err := open()
		if err != nil {
			return Droplet{}, err
		}
		return readDroplet(do, name, now(), priceOptional)
	}}
}

// ProductDropletSource is DropletSource for a product box, whose DigitalOcean tag is its name.
func ProductDropletSource(open func() (Cloud, error), name string, now func() time.Time) Source {
	source := dropletSource(open, name, now, true)
	source.N = SourceName(ProductDropletKind, name)
	return source
}

// DigitalOceanFrom opens DigitalOcean with the admin key in the secrets, over http (nil: the usual client with its time limit).
func DigitalOceanFrom(s Secrets, http *http.Client) func() (Cloud, error) {
	return func() (Cloud, error) {
		key, err := s.Require(keyDigitalOcean)
		if err != nil {
			return nil, err
		}
		return &cloud.DigitalOcean{Key: key, HTTP: http}, nil
	}
}
