package main

import (
	"flag"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// boxFlag is --box, which every command that works on a box takes.
func boxFlag(flags *flag.FlagSet) *string {
	return flags.String("box", "", "a central Droplet's box file (default: the one this computer's ci-box file names)")
}

// openBox is the box of the box file, or with a product the box of that product, which the box file lists.
func openBox(file, product string) (*cibox.Box, error) {
	box, err := cibox.Open(file, ".")
	if err != nil || product == "" {
		return box, err
	}
	p, err := box.ProductNamed(product)
	if err != nil {
		return nil, err
	}
	return box.ProductBoxOf(p), nil
}
