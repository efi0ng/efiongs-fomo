package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// timingCmd is the shared part of the commands that read a project's timing logs and lists: its flags, its settings
// and its exit codes (2 a wrong command line or unusable settings, 1 a failed read or a problem that stands).
type timingCmd struct {
	name         string
	fs           *flag.FlagSet
	root, config string
	out, errs    io.Writer
}

func newTimingCmd(name string, out, errs io.Writer) *timingCmd {
	c := &timingCmd{name: name, fs: flag.NewFlagSet(name, flag.ContinueOnError), out: out, errs: errs}
	c.fs.SetOutput(io.Discard) // a wrong option is reported once, below
	c.fs.Usage = func() {}
	c.fs.StringVar(&c.root, "root", "", "the project's checkout to read (default: the git top level of the current directory)")
	c.fs.StringVar(&c.config, "config", "", "the settings file (default: factory.toml in --root)")
	return c
}

func (c *timingCmd) failf(code int, format string, a ...any) int {
	fmt.Fprintf(c.errs, "quality %s: %s\n", c.name, fmt.Sprintf(format, a...))
	return code
}

// parse reads the arguments; positional is how many words come before the options (the first of them given as
// positional[0] or nil). done is true when the command is finished (help or a wrong command line) with its exit code.
func (c *timingCmd) parse(args []string, usage string, positional int) (words []string, code int, done bool) {
	for {
		err := c.fs.Parse(args)
		if err == nil && c.fs.NArg() > 0 && len(words) < positional {
			words = append(words, c.fs.Arg(0))
			args = c.fs.Args()[1:]
			continue
		}
		if err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprintf(c.out, "usage: quality %s %s\n\n", c.name, usage)
				c.fs.SetOutput(c.out)
				c.fs.PrintDefaults()
				return nil, 0, true
			}
			return nil, c.failf(exitUsage, "%v", err), true
		}
		if c.fs.NArg() > 0 {
			return nil, c.failf(exitUsage, "unexpected argument %q", c.fs.Arg(0)), true
		}
		if len(words) < positional {
			return nil, c.failf(exitUsage, "%s needs %s", c.name, usage), true
		}
		return words, 0, false
	}
}

// settings loads the project's settings under the root (the git top level by default).
func (c *timingCmd) settings() (*quality.Settings, int, bool) {
	if c.root == "" {
		top, err := gitTop()
		if err != nil {
			return nil, c.failf(exitUsage, "%v", err), false
		}
		c.root = top
	}
	s, err := quality.Load(c.root, c.config)
	if err != nil {
		return nil, c.failf(exitUsage, "%v", err), false
	}
	return s, 0, true
}

func (c *timingCmd) given() map[string]bool {
	given := map[string]bool{}
	c.fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	return given
}

// times prints the time gate's report for one timing log. It never judges: exit 0 whatever it warns of.
func times(args []string, out, errs io.Writer) int {
	c := newTimingCmd("times", out, errs)
	var ciLogs string
	c.fs.StringVar(&ciLogs, "ci-logs", "", "the local copy of ci-logs: adds how many tests are slow in its landing runs")
	words, code, done := c.parse(args, "LOG|latest [options]", 1)
	if done {
		return code
	}
	s, code, ok := c.settings()
	if !ok {
		return code
	}
	path := words[0]
	if path == "latest" {
		var err error
		if path, err = s.LatestLog(c.root); err != nil {
			return c.failf(1, "%v", err)
		}
	}
	lines, err := s.Times(c.root, path)
	if err != nil {
		return c.failf(1, "%v", err)
	}
	if ciLogs != "" {
		hosts, err := s.SlowTests(c.root, ciLogs, "", "full", "")
		if err != nil {
			return c.failf(1, "%v", err)
		}
		n := 0
		for _, h := range hosts {
			n += len(h.Tests)
		}
		last := len(lines) - 1
		lines = append(lines[:last], fmt.Sprintf("%d tests slow in the landing runs (quality slow --ci-logs %s lists them)", n, ciLogs), lines[last])
	}
	fmt.Fprintln(out, strings.Join(lines, "\n"))
	return 0
}

// slow prints the slow list worked out from the landing runs' timing logs in a ci-logs copy; nothing is filed.
func slow(args []string, out, errs io.Writer) int {
	c := newTimingCmd("slow", out, errs)
	var ciLogs, host, scope string
	var asJSON bool
	c.fs.StringVar(&ciLogs, "ci-logs", "", "the local copy of ci-logs holding the landing runs (required; never synced here)")
	c.fs.StringVar(&host, "host", "", "only this host's list (default: one list per host seen)")
	c.fs.StringVar(&scope, "scope", "full", "the landing scope whose runs are compared")
	c.fs.BoolVar(&asJSON, "json", false, "print the lists as JSON: with --host one list, else an object by host")
	if _, code, done := c.parse(args, "--ci-logs FOLDER [options]", 0); done {
		return code
	}
	if ciLogs == "" {
		return c.failf(exitUsage, "--ci-logs is required")
	}
	s, code, ok := c.settings()
	if !ok {
		return code
	}
	hosts, err := s.SlowTests(c.root, ciLogs, host, scope, "")
	if err != nil {
		return c.failf(1, "%v", err)
	}
	switch {
	case asJSON && host != "":
		fmt.Fprintln(out, linear.Encode(hosts[0].JSON()))
	case asJSON:
		fmt.Fprintln(out, linear.Encode(quality.SlowJSON(hosts)))
	default:
		for _, h := range hosts {
			fmt.Fprintf(out, "host %s, scope %s\n", h.Host, scope)
			if len(h.Tests) == 0 {
				fmt.Fprintln(out, "none")
				continue
			}
			fmt.Fprintln(out, strings.Join(quality.TextTable(quality.SlowHeaders, quality.SlowRows(h.Tests)), "\n"))
		}
	}
	return 0
}

// newTests judges the timing records of the new tests a project found and ran. A problem stands as exit 1 unless --draft.
func newTests(args []string, out, errs io.Writer) int {
	c := newTimingCmd("new-tests", out, errs)
	var logFile, rerunFile, idsFile string
	var draft bool
	c.fs.StringVar(&logFile, "log", "", "the timing log of the run of the new tests (required)")
	c.fs.StringVar(&rerunFile, "rerun-log", "", "the timing log of the rerun of the tests that failed")
	c.fs.StringVar(&idsFile, "ids", "", "the new tests' ids, one per line (required)")
	c.fs.BoolVar(&draft, "draft", false, "only report: exit 0 whatever stands")
	if _, code, done := c.parse(args, "--log FILE --ids FILE [options]", 0); done {
		return code
	}
	if logFile == "" || idsFile == "" {
		return c.failf(exitUsage, "--log and --ids are required")
	}
	s, code, ok := c.settings()
	if !ok {
		return code
	}
	limits, err := s.LoadLimits(c.root)
	if err != nil {
		return c.failf(1, "%v", err)
	}
	text, err := os.ReadFile(idsFile)
	if err != nil {
		return c.failf(1, "%v", err)
	}
	var ids []string // one id per line: an id may hold spaces
	for _, line := range strings.Split(string(text), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		fmt.Fprintln(out, "no new tests")
		return 0
	}
	var res quality.NewTestResult
	log, err := quality.ReadTiming(logFile)
	var rerun *quality.TimingLog
	if err == nil && rerunFile != "" {
		rerun, err = quality.ReadTiming(rerunFile)
	}
	if err != nil {
		res.Problems = []string{"the timing log of the run is unreadable: " + err.Error()}
	} else {
		res = s.JudgeNewTests(limits, ids, log, rerun)
	}
	lines := slices.Clone(res.Lines)
	if len(res.Problems) > 0 {
		lines = append(lines, `a final submit would stop at "new tests":`)
		for _, p := range res.Problems {
			lines = append(lines, "  "+p)
		}
	}
	if len(lines) > 0 {
		fmt.Fprintln(out, strings.Join(lines, "\n"))
	}
	if len(res.Problems) > 0 && !draft {
		return 1
	}
	return 0
}

// rerunIDs prints the ids to rerun after a suite: exit 0 when there are any, else 1.
func rerunIDs(args []string, out, errs io.Writer) int {
	c := newTimingCmd("rerun-ids", out, errs)
	var logFile string
	var status, limit int
	c.fs.StringVar(&logFile, "log", "", "the suite's timing log (required)")
	c.fs.IntVar(&status, "status", 0, "the suite's exit status (required)")
	c.fs.IntVar(&limit, "cap", quality.RerunCap, "the most failures to rerun")
	if _, code, done := c.parse(args, "--log FILE --status N [options]", 0); done {
		return code
	}
	if logFile == "" || !c.given()["status"] {
		return c.failf(exitUsage, "--log and --status are required")
	}
	if limit > quality.RerunCap { // the landing's verdict uses the one maximum: a larger one here would rerun what it would not excuse
		return c.failf(exitUsage, "--cap may lower the most failures to rerun (%d), never raise it", quality.RerunCap)
	}
	s, code, ok := c.settings()
	if !ok {
		return code
	}
	log, err := quality.ReadTiming(logFile)
	if err != nil {
		return c.failf(1, "%v", err)
	}
	ids := quality.RerunIDs(log, status, s.TestsFailedStatus, limit)
	if len(ids) == 0 {
		return 1
	}
	fmt.Fprintln(out, strings.Join(ids, "\n"))
	return 0
}

// lists parses the project's known-flaky list, budgets file and approved-slow list as `quality` reads them.
func lists(args []string, out, errs io.Writer) int {
	c := newTimingCmd("lists", out, errs)
	if _, code, done := c.parse(args, "[options]", 0); done {
		return code
	}
	s, code, ok := c.settings()
	if !ok {
		return code
	}
	faults := s.CheckLists(c.root)
	for _, f := range faults {
		fmt.Fprintln(out, "fault  "+strings.ReplaceAll(f.Error(), "\n", " "))
	}
	if len(faults) > 0 {
		return 1
	}
	fmt.Fprintln(out, "lists: all parse")
	return 0
}
