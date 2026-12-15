// Command linear is a small client for Linear's GraphQL API.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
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
	return fmt.Sprintf("linear v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

const (
	exitFailed = 1
	exitUsage  = 2
)

const description = "Linear issues through the GraphQL API."

func usage(w io.Writer) {
	fmt.Fprintf(w, "usage: linear [--json] COMMAND [options]\n       linear --version\n\n%s\n\noptions:\n"+
		"  --json     print the result as JSON\n  --version  print the version\n\ncommands:\n", description)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-18s%s\n", c.name, c.help)
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, linear.OSEnv()))
}

// usageError is a wrong command line, as opposed to a command that failed.
type usageError string

func (e usageError) Error() string { return string(e) }

func run(args []string, out, errs io.Writer, env *linear.Env) int {
	asJSON := false
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "--json":
			asJSON = true
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "-h", "--help":
			usage(out)
			return 0
		default:
			fmt.Fprintf(errs, "linear: unknown option %s\n", args[0])
			usage(errs)
			return exitUsage
		}
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(errs, "linear: a command is needed")
		usage(errs)
		return exitUsage
	}
	text, err := runCommand(args[0], args[1:], asJSON, env, out)
	var bad usageError
	switch {
	case err == nil:
		fmt.Fprintln(out, text)
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &bad):
		fmt.Fprintf(errs, "linear %s: %v\n", args[0], err)
		return exitUsage
	}
	fmt.Fprintf(errs, "error: %v\n", err)
	return exitFailed
}

// runCommand returns what to print: the JSON of the result, or its text form.
func runCommand(name string, args []string, asJSON bool, env *linear.Env, out io.Writer) (string, error) {
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return "", usageError(fmt.Sprintf("unknown command %q (run linear --help)", name))
	}
	cmd := commands[i]
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // a wrong option is reported once, by run; -h prints below
	fs.Usage = func() {}
	var o options
	if cmd.flags != nil {
		cmd.flags(fs, &o)
	}
	positional, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(out, "usage: linear %s [options] %s\n\n%s\n\n", name, strings.Join(cmd.args, " "), cmd.help)
		fs.SetOutput(out)
		fs.PrintDefaults()
		if cmd.epilog != "" {
			fmt.Fprintf(out, "\n%s\n", cmd.epilog)
		}
		return "", err
	}
	if err != nil {
		return "", usageError(err.Error())
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for _, r := range cmd.required {
		if !given[r] {
			return "", usageError("--" + r + " is required")
		}
	}
	most := len(cmd.args)
	least := most - strings.Count(strings.Join(cmd.args, " "), "?")
	if len(positional) < least || len(positional) > most {
		return "", usageError(fmt.Sprintf("expected %s argument(s), got %d", countRange(least, most), len(positional)))
	}
	c, err := linear.ClientFromEnv(env)
	if err != nil {
		return "", err
	}
	result, err := cmd.run(c, &o, positional, env)
	if err != nil {
		return "", err
	}
	if asJSON {
		return linear.Encode(result.Data), nil
	}
	return result.Text, nil
}

func countRange(least, most int) string {
	if least == most {
		return fmt.Sprint(most)
	}
	return fmt.Sprintf("%d to %d", least, most)
}

// parseInterspersed parses flags that may come before, between or after the positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}
