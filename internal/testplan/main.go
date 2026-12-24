// testplan reads the test exclusion file (.github/test-exclusions.txt) for the check workflows.
//
//	go run ./internal/testplan packages        every package of the module except this system's exclusions, one ./path a line
//	go run ./internal/testplan check --base R  fails when the file is deleted or has an entry the base R does not
//
// The file is a baseline set once, on the first full run on Windows and Mac, and it only shrinks (owner, 2026-12-24): a
// package leaves it when fixed, and an entry added loosens a check, which is the owner's word.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// File is the exclusion file, relative to the repository root.
const File = ".github/test-exclusions.txt"

var keyPattern = regexp.MustCompile(`^FOMO-[0-9]+$`)

// Entry is one excluded package on one system, with the catalog issue that holds its failure.
type Entry struct{ System, Package, Key string }

func (e Entry) id() string { return e.System + " " + e.Package }

// Parse reads the file: `<system> <package> <key>` a line, `#` comments and blank lines left out. The systems are Go's
// GOOS names (windows, darwin); the package is its path from the module root (internal/pmcheck).
func Parse(r io.Reader) ([]Entry, error) {
	var entries []Entry
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 || (f[0] != "windows" && f[0] != "darwin") || !keyPattern.MatchString(f[2]) {
			return nil, fmt.Errorf("%s:%d: want `<windows|darwin> <package> FOMO-<n>`, got %q", File, n, strings.TrimSpace(sc.Text()))
		}
		e := Entry{f[0], f[1], f[2]}
		if seen[e.id()] {
			return nil, fmt.Errorf("%s:%d: %s is listed twice", File, n, e.id())
		}
		seen[e.id()] = true
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

// Packages is all without the system's excluded ones. An entry that names no package is an error: a package that was
// deleted or renamed leaves the file with it, and a misspelt name would exclude nothing.
func Packages(all []string, system string, entries []Entry) ([]string, error) {
	have := map[string]bool{}
	for _, p := range all {
		have[p] = true
	}
	skip := map[string]bool{}
	for _, e := range entries {
		if !have[e.Package] {
			return nil, fmt.Errorf("%s: %s is not a package of the module; delete the entry", File, e.id())
		}
		if e.System == system {
			skip[e.Package] = true
		}
	}
	var out []string
	for _, p := range all {
		if !skip[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// Added is the entries of head that base does not have (the same system and package, whatever the key).
func Added(base, head []Entry) []Entry {
	had := map[string]bool{}
	for _, e := range base {
		had[e.id()] = true
	}
	var added []Entry
	for _, e := range head {
		if !had[e.id()] {
			added = append(added, e)
		}
	}
	return added
}

func main() {
	fs := flag.NewFlagSet("testplan", flag.ExitOnError)
	base := fs.String("base", "", "check: the git ref the file is compared with")
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: testplan packages | check --base <ref>")
		os.Exit(2)
	}
	fs.Parse(os.Args[2:])
	var err error
	switch os.Args[1] {
	case "packages":
		err = packages(os.Stdout)
	case "check":
		err = check(*base, os.Stdout)
	default:
		err = errors.New("unknown command " + os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "testplan:", err)
		os.Exit(1)
	}
}

func readFile() ([]Entry, error) {
	f, err := os.Open(File)
	if err != nil {
		return nil, fmt.Errorf("%s must exist (empty once every package is fixed): %w", File, err)
	}
	defer f.Close()
	return Parse(f)
}

// fail says why a command failed, with what it wrote on stderr.
func fail(what string, err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%s: %w\n%s", what, err, strings.TrimSpace(string(ee.Stderr)))
	}
	return fmt.Errorf("%s: %w", what, err)
}

func packages(w io.Writer) error {
	entries, err := readFile()
	if err != nil {
		return err
	}
	out, err := command.New("go", "list", "-f", "{{.ImportPath}}", "./...").Output()
	if err != nil {
		return fail("go list", err)
	}
	mod, err := command.New("go", "list", "-m").Output()
	if err != nil {
		return fail("go list -m", err)
	}
	prefix := strings.TrimSpace(string(mod))
	var all []string
	for _, p := range strings.Fields(string(out)) {
		all = append(all, strings.TrimPrefix(strings.TrimPrefix(p, prefix), "/"))
	}
	sort.Strings(all)
	kept, err := Packages(all, runtime.GOOS, entries)
	if err != nil {
		return err
	}
	for _, p := range kept {
		if p == "" {
			p = "."
		} else {
			p = "./" + p
		}
		fmt.Fprintln(w, p)
	}
	return nil
}

func check(base string, w io.Writer) error {
	if base == "" {
		return errors.New("check needs --base <ref>")
	}
	head, err := readFile()
	if err != nil {
		return err
	}
	// An unreadable base must not read as "the change creates it".
	if err := command.New("git", "rev-parse", "--verify", "--quiet", base+"^{commit}").Run(); err != nil {
		return fmt.Errorf("cannot read the base %s: %w", base, err)
	}
	// A readable base without the file is the change that creates it.
	if command.New("git", "cat-file", "-e", base+":"+File).Run() != nil {
		fmt.Fprintf(w, "testplan: %s has no %s; this change creates it\n", base, File)
		return nil
	}
	text, err := command.New("git", "show", base+":"+File).Output()
	if err != nil {
		return fmt.Errorf("git show %s:%s: %w", base, File, err)
	}
	old, err := Parse(strings.NewReader(string(text)))
	if err != nil {
		return fmt.Errorf("the base's file: %w", err)
	}
	if added := Added(old, head); len(added) > 0 {
		var names []string
		for _, e := range added {
			names = append(names, e.id())
		}
		return fmt.Errorf("%s only shrinks (owner, 2026-12-24); entries added: %s", File, strings.Join(names, ", "))
	}
	fmt.Fprintf(w, "testplan: %s has %d entries, none added to %s's %d\n", File, len(head), base, len(old))
	return nil
}
