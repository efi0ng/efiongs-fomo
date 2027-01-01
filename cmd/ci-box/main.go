// ci-box builds, sets up, stops and checks a CI Droplet: the server that tests and lands pull requests.
// A central Droplet's facts are in its box file, a product box's in that and its product's own two files; this program
// names no project.
// On this computer the box's folder is its box file's: the pin there names the Factory's programs and the .env there this
// computer's files, so the current folder changes nothing.
// Exit 0 done, 1 a refusal or a failure, 2 a bad command line.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/cloud"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/live"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
)

const usage = `usage: ci-box start [--region R] [--size S] [--name NAME [--program FILE] [--serve]] [--check] [--box FILE]
       (--check says what a start would leave off and what would refuse it, and changes nothing)
       ci-box start --product P [--name NAME --central NAME [--program FILE] [--serve]] [--region R] [--size S] [--ref REF] [--box FILE]
       (a live start of the central Droplet then sees to each product box: an up one whose job service does not answer
       gets the new logins, one with no Droplet is off and is not built; one that fails is named and the
       central Droplet stays up)
       ci-box stop [--wait | --force] [--product P] [--name NAME] [--box FILE]
       ci-box status [--product P] [--name NAME] [--box FILE]
       ci-box set-up [--trial]
       ci-box provision [--trial]
       ci-box self-update
       ci-box settings set KEY=VALUE [--once] [--product P] [--name NAME] [--box FILE]
       ci-box secrets push [--name NAME] [--box FILE]
       ci-box box push [--name NAME] [--box FILE]
       ci-box computer set-up [--name NAME] [--checkout PROJECT=PATH]... [--take NAME]... [--box FILE]
       (makes this computer's keys and fills its settings, secrets, keys, word list and Monitor's file from the
       ops repository, the box file's folder; what differs is named and kept unless --take names it, as printed)
       ci-box computer add NAME agent=U... monitor=U... owner=U... driver=U... "ssh=KEY" [age=age1...] [--box FILE]
       ci-box computer remove NAME [--box FILE]
       ci-box computer set FILE [NAME] [--from FILE] [--box FILE]   (FILE of the ops repository; never a value here)
       ci-box computer import [--replace NAME]... [--plain NAME]... [--key NAME]... [--box FILE]
       (NAME as printed; a name new to the readable settings/ is held back until --plain names it)
       ci-box computer status [--box FILE]
       ci-box computer check [DIR]   (nothing below secrets/ is readable; for a commit and GitHub)
       ci-box computer recovery-key FILE
       ci-box computers ready|release|apply   (the central Droplet: box push runs them)
       ci-box dev-pod-settings [--machine FILE] [--box FILE]
       ci-box memory
       ci-box --version
The box file's folder gives the pin (fomo-agents install) and the .env, whatever folder ci-box runs in.`

const (
	exitFailed = 1
	exitUsage  = 2
	command    = "ci-box"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type usageError string

func (e usageError) Error() string { return string(e) }

func versionLine() string {
	suite := "(devel)"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		suite = info.Main.Version
	}
	return fmt.Sprintf("ci-box v%s (efiongs-fomo %s)", Version, suite)
}

func run(args []string, out, errs io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, usage)
		return exitUsage
	}
	var err error
	switch args[0] {
	case "--version":
		fmt.Fprintln(out, versionLine())
		return 0
	case "start":
		err = startCommand(args[1:], out)
	case "stop":
		err = stopCommand(args[1:], out)
	case "status":
		err = statusCommand(args[1:], out)
	case "set-up":
		err = setUpCommand(args[1:], out, realSetUp())
	case "provision":
		err = provisionCommand(args[1:], out, realSetUp())
	case "self-update":
		err = selfUpdateCommand(args[1:], out)
	case "settings":
		err = settingsCommand(args[1:], out)
	case "secrets":
		err = secretsCommand(args[1:], out)
	case "box":
		err = boxCommand(args[1:], out)
	case "computer":
		err = computerCommand(args[1:], out, realComputer)
	case "computers":
		words := map[string]int{"ready": 1, "release": 1, "apply": 3} // apply HAD SUM
		if len(args) < 2 || words[args[1]] != len(args)-1 {
			err = usageError("computers takes ready, release or apply HAD SUM")
			break
		}
		err = computersServerCommand(args[1:], os.Stdin, out, realSetUp())
	case "dev-pod-settings":
		err = devPodSettingsCommand(args[1:], out)
	case "memory":
		err = memoryCommand(args[1:], out, errs, time.Now, memorySender())
	default:
		err = usageError(fmt.Sprintf("unknown command %q", args[0]))
	}
	var bad usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errReported):
		return exitFailed
	case errors.As(err, &bad):
		fmt.Fprintf(errs, "%s: %v\n%s\n", command, err, usage)
		return exitUsage
	}
	fmt.Fprintf(errs, "%s: %v\n", command, err)
	return exitFailed
}

func statusCommand(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("name", "", "a trial box's own name (default: the box's)")
	product := flags.String("product", "", "the box of this product of the box file (its box or repository)")
	file := boxFlag(flags)
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("status takes only --product, --name and --box")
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
	creds := box.Credentials(where)
	logins := box.CredentialsFor(where, *name)
	serves := serving(box, *name)
	if serves { // its log store, not the live box's, says what its schedules did
		creds = logins
	}
	ctx, stop := interrupt.Context()
	defer stop()
	deps := status.Deps{
		Box:     box,
		Cloud:   &cloud.DigitalOcean{Key: key},
		Tailnet: tailnet.Local{},
		SSH:     remote.SSH{},
		Sweeps: live.Sweeps{Cache: filepath.Join(creds, "ci-logs"), Store: live.LazyStore{Build: func() (live.Syncer, error) {
			return live.LogStore(box, computer, box.CistoreConfigFile(creds))
		}}},
		Pool:        live.PoolLogin{Folder: logins, File: cibox.PoolConfigName},
		TCP:         live.TCP,
		LinksHost:   func() string { return linksHost(computer) },
		Now:         time.Now,
		Out:         out,
		Serving:     serves,
		CommandName: command,
	}
	return status.Run(ctx, deps, *name)
}

// linksHost is the tailnet name the pages' links use: the host of this computer's PAGES_BASE, "" when unknown.
func linksHost(computer *cibox.Computer) string {
	base, err := url.Parse(computer.Get("PAGES_BASE"))
	if err != nil {
		return ""
	}
	return base.Hostname()
}
