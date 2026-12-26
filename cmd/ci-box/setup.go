package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// errReported is a failure already said on standard output, which the caller does not say again.
var errReported = errors.New("reported")

// setUpDeps are what the set-up needs from the machine it runs on, which a test replaces.
type setUpDeps struct {
	Euid    int
	Getenv  func(string) string
	Host    func(out io.Writer) setup.Host
	Fetcher func(box *cibox.Box, getenv func(string) string) (setup.Fetcher, error)
}

func realSetUp() setUpDeps {
	return setUpDeps{Euid: os.Geteuid(), Getenv: os.Getenv, Host: func(out io.Writer) setup.Host { return setup.Root{Out: out} }, Fetcher: pinnedFetcher}
}

// pinnedFetcher fetches the programs the release's own pin names into root's cache, which needs no HOME.
func pinnedFetcher(box *cibox.Box, getenv func(string) string) (setup.Fetcher, error) {
	pin, err := launcher.LoadPin(filepath.Join(box.Root, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		return nil, err
	}
	cache, err := setup.CacheRoot(getenv)
	if err != nil {
		return nil, err
	}
	return setup.Pinned{Source: launcher.Default(), Manifest: pin, Cache: cache, NatsPin: setup.DefaultNats}, nil
}

// setUpCommand is the Droplet's one-shot set-up, run as root from the release's own copy (the project's folder is the working folder).
func setUpCommand(args []string, out io.Writer, d setUpDeps) error {
	flags := flag.NewFlagSet("set-up", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := flags.String("target", "master", "the branch the daemon lands on")
	trial := flags.Bool("trial", false, "a trial box: its daemon is never enabled")
	config := flags.String("config", "", "the project's factory.toml (default: the nearest above the working folder)")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("set-up takes only --target, --trial and --config")
	}
	if d.Euid != 0 {
		return errors.New("set-up is root's one-shot on the Droplet; it changes users, services and system files")
	}
	host := d.Host(out)
	box, err := setUpBox(host, *config)
	if err != nil {
		return err
	}
	fetch, err := d.Fetcher(box, d.Getenv)
	if err != nil {
		return err
	}
	opt := setup.Options{Target: *target, Trial: *trial, Caddy: setup.DefaultCaddy}
	if box.Product != nil {
		err = setup.RunProduct(box, host, fetch, opt)
	} else {
		err = setup.Run(box, host, fetch, setup.DefaultNats, opt)
	}
	if err != nil {
		fmt.Fprintf(out, "provision failed: %v\n", err)
		return errReported
	}
	fmt.Fprintln(out, "provision ok")
	return nil
}

// setUpBox is the box this machine is: a product box by what its start wrote and its product's clone, a central
// Droplet's own copy of its box file, which is all its set-up then reads, else the product's settings.
func setUpBox(host setup.Host, config string) (*cibox.Box, error) {
	product, err := isProductBox(host)
	switch {
	case err != nil:
		return nil, err
	case product && config != "":
		return nil, fmt.Errorf("this box has %s, which says what it is set up from: give no --config", cibox.ProductCopy)
	case product:
		return cibox.OpenProductBox(host.Read)
	}
	text, err := host.Read(cibox.BoxCopy)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return cibox.Load(config, ".")
	case err != nil:
		return nil, fmt.Errorf("%s is there but cannot be read: %w", cibox.BoxCopy, err)
	case config != "":
		return nil, fmt.Errorf("this box has %s, which is all its set-up reads: give no --config", cibox.BoxCopy)
	}
	return cibox.CentralBox(string(text), cibox.BoxCopy, cibox.CentralAppDir)
}

// isProductBox is whether this machine has a product box's ProductCopy.
func isProductBox(host setup.Host) (bool, error) {
	_, err := host.Read(cibox.ProductCopy)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s is there but cannot be read: %w", cibox.ProductCopy, err)
	}
	return true, nil
}
