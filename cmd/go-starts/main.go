// go-starts refuses Go code that starts a program other than through one starter package, so no start can open a
// console window on Windows.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/efi0ng/efiongs-fomo/internal/gostarts"
)

const usage = "usage: go-starts check --root DIR --starter IMPORT_PATH [--allow FILE:FORM ...] [--json] | --version"

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released or `go install`
// binary, "(devel)" under `go run`, and "(devel)" again when there is no build info.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("go-starts v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type allowList []gostarts.Allow

func (a *allowList) String() string { return "" }

func (a *allowList) Set(s string) error {
	allow, err := gostarts.ParseAllow(s)
	if err != nil {
		return err
	}
	*a = append(*a, allow)
	return nil
}

// jsonFinding is the wire form of a finding.
type jsonFinding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// run is the exit status: 0 clean, 1 findings, 2 the check could not run.
func run(args []string, out, errs io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(out, versionLine())
		return 0
	}
	if len(args) == 0 || args[0] != "check" {
		fmt.Fprintln(errs, usage)
		return 2
	}
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(errs)
	root := fs.String("root", "", "the Go module's folder")
	starter := fs.String("starter", "", "import path of the package every program start goes through")
	asJSON := fs.Bool("json", false, "print the findings as one JSON list")
	var allow allowList
	fs.Var(&allow, "allow", "FILE:FORM a start to leave out (repeatable)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if *root == "" || *starter == "" || fs.NArg() > 0 {
		fmt.Fprintln(errs, usage)
		return 2
	}
	found, err := gostarts.Check(*root, *starter, allow)
	if err != nil {
		if errors.Is(err, gostarts.ErrNoPackages) {
			err = fmt.Errorf("%s: %w", *root, err)
		}
		fmt.Fprintf(errs, "go-starts: %v\n", err)
		return 2
	}
	if *asJSON {
		list := make([]jsonFinding, 0, len(found))
		for _, f := range found {
			list = append(list, jsonFinding{f.File, f.Line, f.Code, f.Message})
		}
		data, _ := json.MarshalIndent(list, "", "  ")
		fmt.Fprintln(out, string(data))
	} else {
		for _, f := range found {
			fmt.Fprintf(out, "%s:%d: %s: %s\n", f.File, f.Line, f.Code, f.Message)
		}
	}
	if len(found) > 0 {
		if !*asJSON {
			fmt.Fprintf(out, "go-starts: %d finding(s)\n", len(found))
		}
		return 1
	}
	return 0
}
