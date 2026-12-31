package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/enroll"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
)

func computerCommand(args []string, out io.Writer) error {
	wrong := usageError("computer takes `set-up [--name NAME]` or `add NAME agent=U... monitor=U... owner=U... driver=U... \"ssh=KEY\"`, and --box")
	if len(args) == 0 || (args[0] != "set-up" && args[0] != "add") {
		return wrong
	}
	flags := flag.NewFlagSet("computer "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("name", "", "this computer's name in the list (default: its host name)")
	file := boxFlag(flags)
	words, err := positional(flags, args[1:])
	if err != nil || (args[0] == "set-up" && len(words) > 0) || (args[0] == "add" && *name != "") {
		return wrong
	}
	box, err := openBox(*file, "")
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	deps := enroll.Deps{
		Box: box, Where: cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS},
		Tailnet: tailnet.Local{}, SSH: remote.SSH{}, Out: out,
		DevPods: func() (string, error) {
			computer, err := devPodComputer(box, out)
			if err != nil {
				return "", err
			}
			return computer.Write("")
		},
	}
	if args[0] == "add" {
		err = enroll.Add(deps, words)
	} else {
		if *name == "" {
			host, herr := os.Hostname()
			if herr != nil || enroll.DefaultName(host) == "" {
				return usageError("this computer's host name gives no name: use --name")
			}
			*name = enroll.DefaultName(host)
		}
		ctx, stop := interrupt.Context()
		defer stop()
		err = enroll.SetUp(ctx, deps, *name)
	}
	if errors.Is(err, enroll.ErrRefused) {
		return errReported
	}
	return err
}
