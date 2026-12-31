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
// take a list, release starts a landing daemon a push left held, apply HAD SUM takes the list on its input.
func computersServerCommand(args []string, in io.Reader, out io.Writer, d setUpDeps) error {
	verb := args[0]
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
	if verb == "release" {
		err = setup.ReleaseDaemon(box, host)
	} else {
		var list []byte
		if list, err = io.ReadAll(io.LimitReader(in, listLimit)); err == nil {
			err = setup.ApplyComputers(box, host, setup.Sent{Text: list, Had: args[1], Sum: args[2]}, setup.ListPods)
		}
	}
	if err != nil {
		fmt.Fprintf(out, "%v\n", err)
		return errReported
	}
	return nil
}
