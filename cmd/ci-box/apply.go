package main

import (
	"errors"
	"fmt"
	"io"
	"os/signal"
	"syscall"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// listLimit is far more than any list of computers.
const listLimit = 1 << 20

// computersServerCommand is what `ci-box box push` runs on the central Droplet, as root: ready says this release can
// take a list, hold and release the landing daemon, apply takes the list on its input.
func computersServerCommand(verb string, in io.Reader, out io.Writer, d setUpDeps) error {
	if verb == "ready" {
		fmt.Fprintln(out, files.Ready)
		return nil
	}
	if d.Euid != 0 {
		return errors.New("computers " + verb + " is root's on the central Droplet")
	}
	// A push whose ssh drops still runs to its end: a config half put back would lock everyone out.
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE, syscall.SIGINT)
	host := d.Host(out)
	box, err := setUpBox(host)
	if err != nil {
		return err
	}
	if box.Central == nil {
		return errors.New("only a central Droplet takes the list of computers")
	}
	switch verb {
	case "hold":
		err = setup.HoldDaemon(box, host)
	case "release":
		err = setup.ReleaseDaemon(box, host)
	default:
		var list []byte
		if list, err = io.ReadAll(io.LimitReader(in, listLimit)); err == nil {
			err = setup.ApplyComputers(box, host, list)
		}
	}
	if err != nil {
		fmt.Fprintf(out, "%v\n", err)
		return errReported
	}
	return nil
}
