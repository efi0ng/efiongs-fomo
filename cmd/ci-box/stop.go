package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/live"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
)

func stopCommand(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("stop", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	wait := flags.Bool("wait", false, "when a landing is running, wait for it to finish")
	force := flags.Bool("force", false, "destroy the box whatever it is doing")
	name := flags.String("name", "", "a trial box's own name (default: the box's)")
	product := flags.String("product", "", "the box of this product of the box file (its box or repository)")
	file := boxFlag(flags)
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("stop takes only --wait, --force, --product, --name and --box")
	}
	box, err := openBox(*file, *product)
	if err != nil {
		return err
	}
	if *name == "" {
		*name = box.Droplet.Name
	}
	home, _ := os.UserHomeDir()
	where := cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}
	computer, err := box.Computer(where)
	if err != nil {
		return err
	}
	key, err := computer.Require(cibox.DigitalOceanKey)
	if err != nil {
		return err
	}
	ctx, cancel := interrupt.Context()
	defer cancel()
	folder := ""
	if box.Product == nil { // a product box keeps no login on this computer
		folder = box.CredentialsFor(where, *name)
	}
	deps := stop.Deps{
		Box:     box,
		Cloud:   &cloud.DigitalOcean{Key: key},
		Tailnet: tailnet.Local{},
		SSH:     remote.SSH{},
		Pool: func(folder string) stop.Pool {
			return live.PoolLogin{Folder: folder, File: cibox.PoolConfigName, Values: computer.Get,
				Program: func() (string, error) { return live.Program(box.Root, "pod-pool") }}
		},
		Folder:   folder,
		Template: box.PoolTemplate,
		Pinned:   func() error { return cibox.RequirePin(box.Root) },
		Sleep:    sleep,
		Now:      time.Now,
		Out:      out,
	}
	err = stop.Run(ctx, deps, stop.Options{Name: *name, Wait: *wait, Force: *force})
	if errors.Is(err, stop.ErrRefused) {
		return errReported
	}
	return err
}
