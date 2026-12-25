// Command pages publishes agent pages (.html, .md) to the project's pages repository and prints their links.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/pages"
)

const (
	exitRequest      = 1
	exitUsage        = 2
	exitNotPublished = 3
)

const description = "Publish agent pages to the project's pages repository."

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
	return fmt.Sprintf("pages v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

// command is one subcommand: its help, positional arguments (a trailing ? marks an optional one) and options.
type command struct {
	name, help string
	args       []string
	argHelp    []string
	flags      func(fs *flag.FlagSet, to *string)
	run        func(c *pages.Client, to string, args []string) (string, error)
}

var commands = []command{
	{
		name: "publish", help: "publish a page and print its link",
		args: []string{"FILE"},
		flags: func(fs *flag.FlagSet, to *string) {
			fs.StringVar(to, "to", "", "ISSUE/NAME.html or ISSUE/NAME.md")
		},
		run: func(c *pages.Client, to string, args []string) (string, error) { return c.Publish(args[0], to) },
	},
	{
		name: "remove", help: "remove a page",
		args: []string{"NAME"}, argHelp: []string{"NAME: ISSUE/NAME.html"},
		run: func(c *pages.Client, _ string, args []string) (string, error) { return c.Remove(args[0]) },
	},
	{
		name: "list", help: "list the links of the settings team's pages, or of one issue's",
		args: []string{"ISSUE?"},
		run: func(c *pages.Client, _ string, args []string) (string, error) {
			issue := ""
			if len(args) > 0 {
				issue = args[0]
			}
			links, err := c.List(issue)
			return strings.Join(links, "\n"), err
		},
	},
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "usage: pages COMMAND [options]\n       pages --version\n\n%s\n\noptions:\n  --version  print the version\n\ncommands:\n", description)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-9s%s\n", c.name, c.help)
	}
}

func main() {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "not published: cannot read the current folder: %v\n", err)
		os.Exit(exitNotPublished)
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, dir, os.Stdin, pages.Env{}))
}

// usageError is a wrong command line, as opposed to a command that failed.
type usageError string

func (e usageError) Error() string { return string(e) }

// run is the command; env is the machine's settings and stdin git's credential request (a test passes its own).
func run(args []string, out, errs io.Writer, dir string, stdin io.Reader, env pages.Env) int {
	if len(args) > 0 && args[0] == "credential" {
		return runCredential(args[1:], errs, out, stdin, env)
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "--version":
			fmt.Fprintln(out, versionLine())
			return 0
		case "-h", "--help":
			usage(out)
			return 0
		}
		fmt.Fprintf(errs, "pages: unknown option %s\n", args[0])
		usage(errs)
		return exitUsage
	}
	if len(args) == 0 {
		fmt.Fprintln(errs, "pages: a command is needed")
		usage(errs)
		return exitUsage
	}
	text, err := runCommand(args[0], args[1:], dir, out, env)
	var bad usageError
	var request pages.RequestError
	var np *pages.NotPublished
	switch {
	case err == nil:
		if text != "" {
			fmt.Fprintln(out, text)
		}
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &bad):
		fmt.Fprintf(errs, "pages %s: %v\n", args[0], err)
		return exitUsage
	case errors.As(err, &request):
		fmt.Fprintf(errs, "error: %v\n", err)
		return exitRequest
	case errors.As(err, &np):
		fmt.Fprintf(errs, "not published: %v\n", np.Reason)
		if np.Path != "" {
			fmt.Fprintln(errs, np.Path)
		}
		return exitNotPublished
	}
	fmt.Fprintf(errs, "error: %v\n", err)
	return exitRequest
}

func runCommand(name string, args []string, dir string, out io.Writer, env pages.Env) (string, error) {
	var cmd *command
	for i := range commands {
		if commands[i].name == name {
			cmd = &commands[i]
		}
	}
	if cmd == nil {
		return "", usageError(fmt.Sprintf("unknown command %q (run pages --help)", name))
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // a wrong option is reported once, by run; -h prints below
	fs.Usage = func() {}
	var to string
	if cmd.flags != nil {
		cmd.flags(fs, &to)
	}
	positional, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(out, "usage: pages %s [options] %s\n\n%s\n\n", name, strings.Join(cmd.args, " "), cmd.help)
		for _, a := range cmd.argHelp {
			fmt.Fprintf(out, "  %s\n", a)
		}
		fs.SetOutput(out)
		fs.PrintDefaults()
		return "", err
	}
	if err != nil {
		return "", usageError(err.Error())
	}
	given := false
	fs.Visit(func(*flag.Flag) { given = true })
	if cmd.flags != nil && !given {
		return "", usageError("--to is required")
	}
	most := len(cmd.args)
	least := most - strings.Count(strings.Join(cmd.args, " "), "?")
	if len(positional) < least || len(positional) > most {
		return "", usageError(fmt.Sprintf("expected %s argument(s), got %d", countRange(least, most), len(positional)))
	}
	return cmd.run(&pages.Client{Dir: dir, Env: env}, to, positional)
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
