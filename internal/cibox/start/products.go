package start

import (
	"context"
	"errors"
	"fmt"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// A live central Droplet's start ends by seeing to each product box of its box file, in its order: one that is up is
// given the new logins (see Refresh), one with no Droplet is built. One that fails neither stops the next nor takes the
// central Droplet down.

func (r *run) products(ctx context.Context) error {
	products := r.d.Box.Central.Products
	if len(products) == 0 {
		return nil
	}
	r.say("%s", cibox.ProductBoxesLine)
	var failed []error
	for _, p := range products {
		if err := r.product(ctx, p.Box); err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return fmt.Errorf("the central Droplet was started, but not every product box was brought back:\n%w", errors.Join(failed...))
}

// product sees to one product box. Its error names the box and the command to run.
func (r *run) product(ctx context.Context, box string) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the product box %s: not started, %w. Run `ci-box start --product %s`", box, cutShort(ctx), box)
	}
	r.say("product box %s", box)
	err := Refresh(ctx, r.d, box)
	if !errors.Is(err, ErrNoBox) {
		return err
	}
	err = Run(ctx, r.d, Options{Product: box})
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		err = cutShort(ctx)
	case errors.Is(err, ErrRefused): // the reason was said, not returned
		err = errors.New("it was not built, for the reason said above")
	}
	return fmt.Errorf("the product box %s: %w. Run `ci-box start --product %s`", box, err, box)
}

// cutShort is why a done context ended a start.
func cutShort(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the start's %d minutes ran out: %w", int(startLimit.Minutes()), ctx.Err())
	}
	return fmt.Errorf("interrupted: %w", ctx.Err())
}
