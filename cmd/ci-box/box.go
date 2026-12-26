package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
)

func boxCommand(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "push" {
		return usageError("box takes `push [--name NAME] [--box FILE]`")
	}
	flags := flag.NewFlagSet("box push", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("name", "", "a trial box's own name (default: the central Droplet)")
	file := flags.String("box", "", "the box file (default: the one this computer's ci-box file names)")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 {
		return usageError("box push takes only --name and --box")
	}
	path, err := cibox.BoxFilePath(*file, "")
	if err != nil {
		return err
	}
	if path == "" {
		machine, _ := cibox.MachineFile()
		return fmt.Errorf("no box file: give --box, or name it as box_file in %s", machine)
	}
	box, err := cibox.Open(path, "", ".")
	if err != nil {
		return err
	}
	if *name == "" {
		*name = box.Droplet.Name
	}
	deps, err := filesDeps(box, out)
	if err != nil {
		return err
	}
	deps.Serving = serving(box, *name)
	ctx, stop := interrupt.Context()
	defer stop()
	return filesResult(files.PushBox(ctx, deps, *name))
}
