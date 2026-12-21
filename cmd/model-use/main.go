// model-use reports what the model harnesses on a machine have spent: Claude Code, PI and OpenCode, read from the
// files each keeps under a home folder. `status` is one short JSON line for a guard's report; `sessions` lists each
// top-level session for an account reader; `usage` is one line of tokens and dollars by model; `pass` is one line of what one OpenCode data folder spent; `report` sends them to the broker
// while its input stays open.
package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime/debug"
	"time"
)

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install`
// binary, "(devel)" under `go run`, a pseudo-version for `go build` in a checkout, and "(devel)" when there is none.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("model-use v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

const usage = `usage: model-use status [--home DIR] [--harness-file F] [--paid-env-file F --paid-key NAME] [--process NAME] [--prices F]
       model-use sessions --since SECONDS [--home DIR] [--known F] [--held F] [--paid-env-file F --paid-key NAME] [--prices F]
       model-use usage [--home DIR] [--prices F]
       model-use pass --data DIR [--watch] [--prices F]
       model-use report --token-file F --cache C [--home DIR] [--paid-env-file F --paid-key NAME] [--prices F]
       model-use --version`

const (
	exitFailed = 1
	exitUsage  = 2
	// statusLimit is the most bytes of a status line: past it the model use is dropped, the size limit wins.
	statusLimit = 4000
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now))
}

type usageError string

func (e usageError) Error() string { return string(e) }

func run(args []string, out, errs io.Writer, now func() time.Time) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, usage)
		return exitUsage
	}
	var err error
	switch args[0] {
	case "--version":
		fmt.Fprintln(out, versionLine())
		return 0
	case "status":
		err = statusCommand(args[1:], out, errs, now)
	case "usage":
		err = usageCommand(args[1:], out, errs, now)
	case "pass":
		err = passCommand(args[1:], out, errs)
	case "report":
		ignoreStops()
		err = reportCommand(args[1:], os.Stdin, errs, now)
	case "sessions":
		err = sessionsCommand(args[1:], out, errs, now)
	default:
		err = usageError(fmt.Sprintf("unknown command %q", args[0]))
	}
	var bad usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &bad):
		fmt.Fprintf(errs, "model-use: %v\n%s\n", err, usage)
		return exitUsage
	}
	fmt.Fprintf(errs, "model-use: %v\n", err)
	return exitFailed
}

// commonFlags are the flags both commands take.
type commonFlags struct {
	home, paidEnvFile, paidKey, prices string
}

// addMachine adds the flags that say which machine and prices are read.
func addMachine(flags *flag.FlagSet) *commonFlags {
	c := &commonFlags{}
	flags.StringVar(&c.home, "home", "", "the home folder the harnesses keep their files under (default: the user's)")
	flags.StringVar(&c.prices, "prices", "", "a price list file that replaces the built-in one")
	return c
}

func addCommon(flags *flag.FlagSet) *commonFlags {
	c := addMachine(flags)
	flags.StringVar(&c.paidEnvFile, "paid-env-file", "", "an env file whose lines name the paid key (names only are read)")
	flags.StringVar(&c.paidKey, "paid-key", "", "the paid key's name in --paid-env-file: OpenAI use is money when it is there")
	return c
}

func (c *commonFlags) options(errs io.Writer, now time.Time) (options, error) {
	home := c.home
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return options{}, err
		}
	}
	list, err := prices.Load(c.prices)
	if err != nil {
		fmt.Fprintf(errs, "model-use: the price list is unreadable, every model is unpriced: %v\n", err)
	}
	return options{home: home, paidEnvFile: c.paidEnvFile, paidKey: c.paidKey, prices: list, now: now}, nil
}

func statusCommand(args []string, out, errs io.Writer, now func() time.Time) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(errs)
	common := addCommon(flags)
	harnessFile := flags.String("harness-file", "", "a file whose one line names the harness of the session in use")
	process := flags.String("process", "", "the process name whose running means `tests`")
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	empty := statusLine{Model: statusModel{Unpriced: []string{}}}
	fmt.Fprintln(out, statusText(common, errs, now(), *harnessFile, *process, empty))
	return nil
}

// statusText is the line, or the empty status when it cannot be made: status never fails.
func statusText(common *commonFlags, errs io.Writer, now time.Time, harnessFile, process string, empty statusLine) string {
	o, err := common.options(errs, now)
	if err != nil {
		text, _ := encodeLine(empty)
		return text
	}
	o.harnessFile, o.process = harnessFile, process
	line := status(o)
	text, err := encodeLine(line)
	if err == nil && len(text) > statusLimit { // a pile of model names: the size limit wins
		line.Model = empty.Model
		text, err = encodeLine(line)
	}
	if err != nil {
		text, _ = encodeLine(empty)
	}
	return text
}

// usageCommand prints the machine's model use by model and day on one line within 8000 bytes (the guard drops a longer one).
func usageCommand(args []string, out, errs io.Writer, now func() time.Time) error {
	flags := flag.NewFlagSet("usage", flag.ContinueOnError)
	flags.SetOutput(errs)
	common := addMachine(flags)
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	o, err := common.options(errs, now())
	if err != nil {
		return err
	}
	line, err := fitUsage(usageOf(o))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, line)
	return nil
}

func sessionsCommand(args []string, out, errs io.Writer, now func() time.Time) error {
	flags := flag.NewFlagSet("sessions", flag.ContinueOnError)
	flags.SetOutput(errs)
	common := addCommon(flags)
	since := flags.Float64("since", -1, "epoch seconds: only sessions changed after it are listed (0 for all)")
	knownFile := flags.String("known", "", "a JSON file `{owner Claude session id: [message ids]}`, the reporter's cache")
	heldFile := flags.String("held", "", "a JSON file `{harness: seconds}`: a harness read again from its own earlier time")
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	if *since < 0 {
		return usageError("--since is required")
	}
	in := sessionsInput{since: *since}
	if err := readJSONFile(*knownFile, &in.known); err != nil {
		return fmt.Errorf("--known: %w", err)
	}
	if err := readJSONFile(*heldFile, &in.held); err != nil {
		return fmt.Errorf("--held: %w", err)
	}
	o, err := common.options(errs, now())
	if err != nil {
		return err
	}
	line, err := encodeLine(sessions(o, in))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, line)
	return nil
}

// readJSONFile decodes the file into v. No flag, or a file not made yet (the first read), leaves v empty; a file that
// cannot be read or parsed is an error: reading on without it would count a message twice.
func readJSONFile(path string, v any) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
