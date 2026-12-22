// release makes a release of a repository and checks that a pull request asks for one. The suite's
// .github/workflows/release.yml and check.yml run it, and so do the package's. Its rule comes from release.toml at the
// repository root (settings.go); with none readable, every command refuses and writes nothing.
//
//	release prepare --date YYYYMMDD --message FILE --tag-message FILE
//
// raises what has change files, deletes them, writes the commit and tag messages and prints the tag. The suite's rule
// raises each tool with change files (cmd/<tool>/version.go holds its last released version, "0.0.0" before the
// first) and tags v0.YYYYMMDD.N, N one more than that day's highest; the package's rule raises one version, written
// to CHANGELOG.md, and tags vX.Y.Z.
//
//	release check --base REF
//
// names what a pull request changed without the change file the rule asks for; exit 1 when it names any.
//
//	release build --dist DIR [--mac]
//
// builds every tool for each platform (CGO_ENABLED=0, -trimpath) into DIR as <tool>-<os>-<arch>[.exe], except the Mac
// Monitor, whose window is cgo code; the Windows Monitor is a window program. With --mac it builds only the Mac Monitor
// (cgo), and only on a Mac. Run it in a clean checkout of the tag with DIR outside it, so build info carries the tag as the
// suite version.
//
//	release manifest --suite TAG --dist DIR
//
// prints manifest.json for the binaries in DIR (internal/manifest); it writes nothing and refuses while any binary is
// missing, the Mac Monitor included. build and manifest are the suite's rule only.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
)

// Exit statuses: 0 done, 1 a problem found by check or a refusal of the work, 2 a wrong command line, no readable
// settings file or a check that could not run.
const (
	exitProblems = 1
	exitUsage    = 2
)

// exitError is an error that ends the program with its own status.
type exitError struct {
	error
	code int
}

func main() {
	if len(os.Args) < 2 {
		fail(exitUsage, "usage: release prepare|check|build|manifest ... | --version")
	}
	if os.Args[1] == "--version" {
		fmt.Println(versionLine())
		return
	}
	flags := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	root := flags.String("root", ".", "repository root")
	var run func() error
	switch os.Args[1] {
	case "prepare":
		date := flags.String("date", "", "the UTC date, YYYYMMDD (the suite's rule)")
		message := flags.String("message", "", "file to write the commit message to")
		tagMessage := flags.String("tag-message", "", "file to write the tag message to")
		flags.Parse(os.Args[2:])
		if *message == "" || *tagMessage == "" {
			fail(exitUsage, "prepare needs --message and --tag-message")
		}
		run = func() error {
			s, err := loadSettings(*root)
			if err != nil {
				return err
			}
			tag, err := s.prepare(*root, *date, *message, *tagMessage)
			if err == nil {
				fmt.Println(tag)
			}
			return err
		}
	case "check":
		base := flags.String("base", "", "the ref the pull request is compared with, e.g. origin/main")
		flags.Parse(os.Args[2:])
		if *base == "" {
			fail(exitUsage, "usage: release check --base REF [--root DIR]")
		}
		run = func() error { return checkCommand(*root, *base) }
	case "build":
		dist := flags.String("dist", "", "directory for the binaries, outside the checkout")
		mac := flags.Bool("mac", false, "build only what needs a Mac runner (cgo), and only on a Mac")
		flags.Parse(os.Args[2:])
		run = func() error {
			if err := needSuite(*root); err != nil {
				return err
			}
			return build(*root, *dist, *mac)
		}
	case "manifest":
		suite := flags.String("suite", "", "the release tag")
		dist := flags.String("dist", "", "directory holding the binaries")
		flags.Parse(os.Args[2:])
		run = func() error {
			if err := needSuite(*root); err != nil {
				return err
			}
			return writeManifest(*root, *suite, *dist, os.Stdout)
		}
	default:
		fail(exitUsage, "unknown command "+os.Args[1])
	}
	if err := run(); err != nil {
		var coded exitError
		if errors.As(err, &coded) {
			fail(coded.code, coded.Error())
		}
		fail(exitProblems, err.Error())
	}
}

// versionLine ends with the suite this binary was built from, as every tool's does (the release job checks it).
func versionLine() string {
	suite := "(devel)"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		suite = info.Main.Version
	}
	return fmt.Sprintf("release v%s (efiongs-fomo %s)", Version, suite)
}

func fail(code int, message string) {
	fmt.Fprintln(os.Stderr, "release:", message)
	os.Exit(code)
}

// needSuite refuses build and manifest unless the settings give the suite's rule: the package has no tools to build.
func needSuite(root string) error {
	s, err := loadSettings(root)
	if err != nil {
		return err
	}
	if s.Kind != kindTools {
		return fmt.Errorf("build and manifest are for kind %q; %s says %q", kindTools, settingsFile, s.Kind)
	}
	return nil
}

// checkCommand prints the problems the rule finds and exits 1 when there are any.
func checkCommand(root, base string) error {
	s, err := loadSettings(root)
	if err != nil {
		return err
	}
	problems, err := s.check(root, base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "changecheck:", err)
		os.Exit(exitUsage)
	}
	for _, problem := range problems {
		fmt.Println("changecheck:", problem)
	}
	fmt.Printf("changecheck: %d problem(s)\n", len(problems))
	if len(problems) > 0 {
		os.Exit(exitProblems)
	}
	return nil
}
