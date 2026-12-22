// gostyle fails when the repository's Go is not gofmt-formatted or staticcheck has a finding. The check workflow and
// `plan submit` both run it, so the staticcheck version is pinned here alone.
//
//	go run ./internal/gostyle
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Staticcheck is the pinned staticcheck module (2026.2.2). A new release is taken by changing this line and fixing
// what it finds.
const Staticcheck = "honnef.co/go/tools/cmd/staticcheck@v0.8.2"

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
	if len(files) > 0 {
		return 1
	}
	return 0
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
