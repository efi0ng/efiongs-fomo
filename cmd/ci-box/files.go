package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/devpodsettings"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

// positional parses a command line where options may come before or after its words (as `settings set KEY=VALUE --once` is typed), and gives the words.
func positional(flags *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return words, nil
		}
		words = append(words, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// filesDeps is what `settings set` and `secrets push` need: the box's facts and this computer's values.
func filesDeps(box *cibox.Box, out io.Writer) (files.Deps, error) {
	home, _ := os.UserHomeDir()
	where := cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}
	computer, err := box.Computer(where)
	if err != nil {
		return files.Deps{}, err
	}
	return files.Deps{
		Box: box, Values: computer, Tailnet: tailnet.Local{}, SSH: remote.SSH{}, Out: out, Home: home,
		Ceiling: func(ctx context.Context) (float64, error) { return approvedCeiling(ctx, box, out) },
		AppLogin: func(ctx context.Context, id, keyFile string) (string, error) {
			return (&githubapp.Client{ClientID: id, KeyFile: keyFile}).BotLogin(ctx)
		},
	}, nil
}

// serving is whether this computer started the box named name as a box file's trial that serves.
func serving(box *cibox.Box, name string) bool {
	home, _ := os.UserHomeDir()
	where := cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}
	return box.Central != nil && name != box.Droplet.Name && cibox.Serves(box.CredentialsFor(where, name))
}

// approvedCeiling is the spend setting's highest value as the project's owner-approved revision gives it: origin's landing
// target ([plan] base), fetched first, never the working tree or a local commit: no change of the checkout can raise it.
func approvedCeiling(ctx context.Context, box *cibox.Box, out io.Writer) (float64, error) {
	plan, err := planconf.Load(box.Root)
	if err != nil {
		return 0, err
	}
	env := landing.NewEnv(box.Landing, box.Root, "", nil, func(line string) { fmt.Fprintln(out, line) })
	return env.NewSpend(plan.Base).Within(ctx, math.MaxFloat64)
}

func settingsCommand(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "set" {
		return usageError("settings takes `set KEY=VALUE [--once] [--product P] [--name NAME] [--box FILE | --config FILE]`")
	}
	flags := flag.NewFlagSet("settings set", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	once := flags.Bool("once", false, "the next landing reads it and it is gone; the scheduled run never does")
	name := flags.String("name", "", "a trial box's own name (default: the project's Droplet)")
	product := flags.String("product", "", "the box of this product of the box file (its box or repository)")
	source := sourceFlags(flags)
	words, err := positional(flags, args[1:])
	if err != nil || len(words) != 1 {
		return usageError("settings set takes KEY=VALUE, --once, --product, --name, --box and --config")
	}
	box, err := source.open()
	if err != nil {
		return err
	}
	deps, err := filesDeps(box, out)
	if err != nil {
		return err
	}
	ctx, stop := interrupt.Context()
	defer stop()
	if *product != "" {
		p, err := box.ProductNamed(*product)
		if err != nil {
			return err
		}
		home, _ := os.UserHomeDir()
		productBox, err := productBoxAtTarget(ctx, box, p, home)
		if err != nil {
			return err
		}
		deps.Box, box = productBox, productBox
		deps.Ceiling = func(context.Context) (float64, error) { return productBox.Landing.SpendCeiling, nil }
	}
	if *name == "" {
		*name = box.Droplet.Name
	}
	return filesResult(files.Set(ctx, deps, files.SetOptions{Assignment: words[0], Once: *once, Name: *name}))
}

func secretsCommand(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "push" {
		return usageError("secrets takes `push [--name NAME] [--box FILE | --config FILE]`")
	}
	flags := flag.NewFlagSet("secrets push", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("name", "", "a trial box's own name (default: the project's Droplet)")
	source := sourceFlags(flags)
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 {
		return usageError("secrets push takes only --name, --box and --config")
	}
	box, err := source.open()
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
	return filesResult(files.Push(ctx, deps, files.PushOptions{Name: *name}))
}

// filesResult is a refusal already said as the program's reported failure.
func filesResult(err error) error {
	if errors.Is(err, files.ErrRefused) {
		return errReported
	}
	return err
}

func devPodSettingsCommand(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("dev-pod-settings", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	machine := flags.String("machine", "", "the file to write (default: the Factory's own place under the user config folder)")
	source := sourceFlags(flags)
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("dev-pod-settings takes only --machine, --box and --config")
	}
	box, err := source.open()
	if err != nil {
		return err
	}
	computer, err := devPodComputer(box)
	if err != nil {
		return err
	}
	written, err := computer.Write(*machine)
	var refused devpodsettings.Refused
	if errors.As(err, &refused) {
		fmt.Fprintf(out, "dev-pod-settings: %s\n", refused)
		return errReported
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "dev-pod machine file: %s\n", written)
	return nil
}

// devPodComputer is this computer as the machine file is made from it.
func devPodComputer(box *cibox.Box) (devpodsettings.Computer, error) {
	home, _ := os.UserHomeDir()
	where := cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS}
	computer, err := box.Computer(where)
	if err != nil {
		return devpodsettings.Computer{}, err
	}
	return devpodsettings.Computer{Box: box, Where: where, Get: computer.Get, Denylist: globalGitSetting(devpodsettings.DenylistSetting)}, nil
}

// globalGitSetting reads a setting of this computer's global git configuration ("" when it is not set or git cannot be run).
func globalGitSetting(name string) func() string {
	return func() string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := starter.Context(ctx, "git", "config", "--global", "--includes", name).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSuffix(string(out), "\n")
	}
}
