package status

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

// productBoxLines say which of a central Droplet's product boxes are up and which are off.
func (d Deps) productBoxLines(ctx context.Context, say func(string, ...any)) error {
	for _, p := range d.Box.Central.Products {
		if _, err := d.dropletLine(ctx, p.Box, fmt.Sprintf("product box %s (%s)", p.Box, p.Repo), d.offWords(p.Box), say); err != nil {
			return err
		}
	}
	return nil
}

// offWords are what is said of a product box with no Droplet: it was turned off, not lost.
func (d Deps) offWords(box string) string {
	return fmt.Sprintf("off, `%s start --product %s` starts it", d.CommandName, box)
}

// onProductBox is what is on a product box: the Factory release it is on, its jobs and its swap.
func (d Deps) onProductBox(ctx context.Context, ip string, say func(string, ...any)) {
	say("%s", ReleaseLine(readTools(ctx, d, ip)))
	say("%s", d.jobsLine(ctx, ip))
	say("%s", d.swapLine(ctx, ip))
}

// ReleaseLine is the Factory release a product box's self-update keeps it on, from its note.
func ReleaseLine(rec *selfupdate.Record) string {
	if rec == nil || text(rec.Package) == "" {
		return "release: not known (the box's self-update has not noted it yet)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "release: Factory package %s", *rec.Package)
	if f := rec.PackageFailure; f != nil {
		fmt.Fprintf(&b, "; Factory package %s failed at %s: %s", f.Package, f.At, f.Reason)
	}
	return b.String()
}
