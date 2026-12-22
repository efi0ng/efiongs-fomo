// gostyle fails when the repository's Go is not gofmt-formatted, staticcheck has a finding, or non-test code starts a
// program other than through the starter (package gostarts). The check workflow and `plan submit` both run it, so the
// staticcheck version is pinned here alone.
//
//	go run ./internal/gostyle
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/gostarts"
)

// Staticcheck is the pinned staticcheck module (2026.2.2). A new release is taken by changing this line and fixing
// what it finds.
const Staticcheck = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"

// Starter is the package every program start goes through; the rule leaves the package itself out.
const Starter = "github.com/efi0ng/efiongs-fomo/command"

// Exemptions are the program starts the rule leaves out, each with its reason (the plan's decision 6, agreed by the
// owner, 2026-12-22). Test files are never loaded; scripts are outside the rule. Nothing is added without the owner.
var Exemptions = []gostarts.Allow{
	// Replaces the process; nothing new starts.
	{File: "internal/startproc/start_unix.go", Form: "syscall.Exec"},
	// The Monitor's sign-in runs in a pseudo-console: no window, by design.
	{File: "internal/monitor/logins/claude_windows.go", Form: "windows.CreateProcess"},
	// Opens a link in the browser: meant to be seen.
	{File: "internal/monitor/window/openlink_windows.go", Form: "windows.ShellExecute"},
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	os.Exit(run(*root, os.Stdout, os.Stderr))
}

// run is the exit status: 0 clean, 1 a file to format or a finding, 2 a check that could not run.
func run(root string, stdout, stderr io.Writer) int {
	files, err := unformatted(root)
	if err != nil {
		fmt.Fprintln(stderr, "gostyle:", err)
		return 2
	}
	for _, f := range files {
		fmt.Fprintf(stdout, "gostyle: %s is not gofmt-formatted (gofmt -w %s)\n", f, f)
	}
	fmt.Fprintf(stdout, "gostyle: gofmt: %d file(s) to format\n", len(files))
	cmd := command.New("go", "run", Staticcheck, "./...")
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, stdout, stderr
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			fmt.Fprintln(stderr, "gostyle: staticcheck could not run:", err)
			return 2
		}
		fmt.Fprintln(stdout, "gostyle: staticcheck has findings")
		return 1
	}
	fmt.Fprintln(stdout, "gostyle: staticcheck: no findings")
	starts, code := programStarts(root, stdout, stderr)
	if code == 2 {
		return 2
	}
	if len(files) > 0 || starts > 0 {
		return 1
	}
	return 0
}

// programStarts runs the program-start rule on root and prints each refusal: the count, and 2 when the rule could not run
// (a package that does not load or type-check is that, never a pass). A root with no package at all (browsertest holds
// only tests) has nothing to refuse.
func programStarts(root string, stdout, stderr io.Writer) (int, int) {
	found, err := gostarts.Check(root, Starter, Exemptions)
	if err != nil && !errors.Is(err, gostarts.ErrNoPackages) {
		fmt.Fprintln(stderr, "gostyle: program-start check could not run:", err)
		return 0, 2
	}
	for _, f := range found {
		fmt.Fprintf(stdout, "gostyle: %s:%d: %s: start programs with `command` (owner, 2026-12-11: no console windows)\n", f.File, f.Line, f.Message)
	}
	fmt.Fprintf(stdout, "gostyle: program starts: %d refused\n", len(found))
	return len(found), 0
}

// unformatted is the Go files under root that gofmt would change, as `gofmt -l` names them.
func unformatted(root string) ([]string, error) {
	var out, errOut bytes.Buffer
	cmd := command.New("gofmt", "-l", ".")
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("gofmt -l failed: %v: %s", err, strings.TrimSpace(errOut.String()))
	}
	return strings.FieldsFunc(out.String(), func(r rune) bool { return r == '\n' || r == '\r' }), nil
}
