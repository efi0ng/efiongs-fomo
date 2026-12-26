package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// provisionCommand is a central Droplet's or product box's provisioning, run as root by its service and by a start: the
// packages, then on a central Droplet the Factory's release and on a product box the product's clone and script, then
// that release's set-up.
func provisionCommand(args []string, out io.Writer, d setUpDeps) error {
	flags := flag.NewFlagSet("provision", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	trial := flags.Bool("trial", false, "a trial box: its daemon is never enabled")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("provision takes only --trial")
	}
	if d.Euid != 0 {
		return errors.New("provision is root's on a central Droplet; it installs packages and sets the box up")
	}
	host := d.Host(out)
	product, err := isProductBox(host)
	if err != nil {
		return err
	}
	var ok bool // err below is the provisioning's own, a failure before any service changed
	if product {
		ok, err = setup.ProvisionProduct(host, cibox.TrialProgram, *trial)
	} else {
		var box *cibox.Box
		box, err = setUpBox(host, "")
		if err == nil && box.Central == nil {
			err = errors.New("provision is for a central Droplet or a product box; a product's one box runs its own script")
		}
		if err != nil {
			return err
		}
		ok, err = setup.Provision(box, host, cibox.TrialProgram, *trial)
	}
	if err != nil {
		fmt.Fprintf(out, "provision failed: %v\n", err)
		return errReported
	}
	if !ok { // the set-up said why
		return errReported
	}
	return nil
}
