// Command linear is a small client for Linear's GraphQL API.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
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

// commandHelp lists each command with its help string, in the order help shows them.
var commandHelp = []struct{ name, help string }{
	{"check-setup", "check the login works and the team has the statuses and labels the workflow needs (read only)"},
	{"team", "show a team's statuses and labels"},
	{"show", "show an issue with its project, relations, attachments, sub-issues and comments"},
	{"list", "list a team's issues"},
	{"milestones", "list a project's milestones with their progress"},
}

const description = "Linear issues through the GraphQL API."

func usage(w io.Writer) {
	fmt.Fprintf(w, "usage: linear [--json] COMMAND [options]\n       linear --version\n\n%s\n\noptions:\n"+
		"  --json     print the result as JSON\n  --version  print the version\n\ncommands:\n", description)
	for _, c := range commandHelp {
		fmt.Fprintf(w, "  %-13s%s\n", c.name, c.help)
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
	known := false
	for _, c := range commandHelp {
		known = known || c.name == name
	}
	if !known {
		return "", usageError(fmt.Sprintf("unknown command %q (run linear --help)", name))
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // a wrong option is reported once, by run; -h prints below
	fs.Usage = func() {}
	var team, label, project, status, delegate, milestone string
	var labels labelList
	var topLevel, open, allPages, full bool
	needTeam := false
	switch name {
	case "check-setup":
		needTeam = true
		fs.StringVar(&label, "label", "", "the project label too, when the project uses one")
	case "team":
		needTeam = true
	case "list":
		needTeam = true
		fs.StringVar(&status, "status", "", "only issues in this status (name in any case)")
		fs.Var(&labels, "label", "only issues with this label (name in any case); repeat for issues that have every one")
		fs.BoolVar(&topLevel, "top-level", false, "leave out sub-issues")
		fs.StringVar(&delegate, "delegate", "", "only issues delegated to 'me', 'owner', or a user's name, display name or email")
		fs.StringVar(&project, "project", "", "only issues in this project (name in any case)")
		fs.StringVar(&milestone, "milestone", "", "only issues in this milestone of --project (name in any case)")
		fs.BoolVar(&open, "open", false, "leave out issues that are Done or Canceled")
		fs.BoolVar(&allPages, "all-pages", false, "read every page, not only the first 100 issues")
		fs.BoolVar(&full, "full", false, "add description, url, createdAt, the status type and the first 50 comment bodies "+
			"of each issue (shown by --json; 50 issues a page)")
	case "milestones":
		fs.StringVar(&project, "project", "", "project name (any case)")
	}
	if needTeam {
		fs.StringVar(&team, "team", "", "team key, e.g. ABC")
	}
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(out, "usage: linear %s [options]\n\n", name)
			fs.SetOutput(out)
			fs.PrintDefaults()
			return "", err
		}
		return "", usageError(err.Error())
	}
	want := 0
	if name == "show" {
		want = 1
	}
	if len(positional) != want {
		return "", usageError(fmt.Sprintf("expected %d argument(s), got %d", want, len(positional)))
	}
	if needTeam && team == "" {
		return "", usageError("--team is required")
	}
	if name == "milestones" && project == "" {
		return "", usageError("--project is required")
	}
	c, err := linear.ClientFromEnv(env)
	if err != nil {
		return "", err
	}
	var result any
	var format func() string
	switch name {
	case "team":
		r, err := c.Team(team)
		result, format = r, func() string { return linear.FormatTeam(r) }
		if err != nil {
			return "", err
		}
	case "check-setup":
		r, err := c.CheckSetup(team, label)
		if err != nil {
			return "", err
		}
		result, format = r, func() string { return linear.FormatCheckSetup(r) }
	case "show":
		r, err := c.Show(positional[0])
		if err != nil {
			return "", err
		}
		result, format = r, func() string { return linear.FormatIssue(r) }
	case "list":
		r, err := c.List(linear.ListOptions{Team: team, Status: status, Labels: labels, TopLevel: topLevel,
			Delegate: delegate, Project: project, Milestone: milestone, OpenOnly: open, AllPages: allPages, Full: full}, env)
		if err != nil {
			return "", err
		}
		result, format = r, func() string { return linear.FormatList(r) }
	case "milestones":
		r, err := c.Milestones(project)
		if err != nil {
			return "", err
		}
		result, format = r, func() string { return linear.FormatMilestones(r) }
	}
	if asJSON {
		return linear.Encode(result), nil
	}
	return format(), nil
}

// labelList is a repeatable string option.
type labelList []string

func (l *labelList) String() string     { return strings.Join(*l, ",") }
func (l *labelList) Set(v string) error { *l = append(*l, v); return nil }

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
