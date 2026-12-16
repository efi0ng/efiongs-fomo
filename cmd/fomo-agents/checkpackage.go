package main

import (
	"fmt"
	"io"

	"github.com/efi0ng/efiongs-fomo/internal/pkgcheck"
)

// exitProblems is `check-package` finding a problem in the package.
const exitProblems = 1

// checkPackage is `fomo-agents check-package [DIR]`: it reads the package folder DIR (default: the current folder) and
// writes nothing. One `error:` line for each problem; exit 1 when there are any.
func checkPackage(args []string, out, errs io.Writer, e env) int {
	if len(args) > 1 {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	dir := e.cwd
	if len(args) == 1 {
		dir = args[0]
	}
	problems, err := pkgcheck.Check(dir)
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: %v\n", err)
		return exitFailed
	}
	for _, p := range problems {
		fmt.Fprintln(out, "error: "+p)
	}
	if len(problems) > 0 {
		return exitProblems
	}
	return exitDone
}
