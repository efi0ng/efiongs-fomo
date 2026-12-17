package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/accounthooks"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
)

// accountCommand answers a launcher that cannot read TOML: `model HARNESS` is the orchestrator model of
// [agents.<harness>] (an empty line when none), `hook NAME` the command of [account.<NAME>] for this operating system
// (an empty line when none). The answer is on stdout, one line per command's own lines.
func accountCommand(args []string, out, errs io.Writer, e env) int {
	var name string
	rest := args[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		name, rest = rest[0], rest[1:]
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	o := commonFlags(flags, e)
	if err := flags.Parse(rest); err != nil || flags.NArg() != 0 || name == "" {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	path, err := agentconf.Find(o.config, e.cwd)
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		return exitFailed
	}
	if args[0] == "model" {
		return printModel(name, path, out, errs)
	}
	return printHook(name, path, out, errs, e.launch.windows)
}

func printModel(harness, path string, out, errs io.Writer) int {
	if !slices.Contains(agentconf.Harnesses, harness) {
		fmt.Fprintf(errs, "fomo-agents: model needs a harness: %s\n%s\n", strings.Join(agentconf.Harnesses, ", "), usage)
		return exitUsage
	}
	cfg, err := agentconf.Load(path)
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(out, cfg.Harness[harness].Model)
	return exitDone
}

func printHook(name, path string, out, errs io.Writer, windows bool) int {
	hooks, err := accounthooks.Read(path)
	if err == nil {
		var c accounthooks.Command
		if c, err = hooks.Named(name); err == nil {
			goos := "linux"
			if windows {
				goos = "windows"
			}
			fmt.Fprintln(out, c.For(goos))
			return exitDone
		}
		fmt.Fprintf(errs, "fomo-agents: %v\n%s\n", err, usage)
		return exitUsage
	}
	fmt.Fprintf(errs, "fomo-agents: %v\n", err)
	return exitFailed
}
