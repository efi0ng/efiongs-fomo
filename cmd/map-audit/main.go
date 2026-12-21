// map-audit judges a project's map audit with no model: what the pass runs before it finishes, and the next card to audit.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/mapaudit"
)

const usage = "usage: map-audit accept --settings FILE --card CARD --report FILE|- | next --settings FILE [--skip CARD,CARD] [--map-check PROGRAM] | --version   (each takes --root DIR)"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// suiteVersion is the efiongs-fomo version in build info: the release tag in a released binary, "(devel)" otherwise.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("map-audit v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

// run returns 0 when the command succeeded, 1 when its answer is no (a failed check, no card left), 2 when it could not run.
func run(args []string, stdin io.Reader, out, errs io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errs, usage)
		return 2
	}
	if args[0] == "--version" {
		fmt.Fprintln(out, versionLine())
		return 0
	}
	flags := flag.NewFlagSet("map-audit", flag.ContinueOnError)
	flags.SetOutput(errs)
	root := flags.String("root", ".", "the repository root")
	settingsFile := flags.String("settings", "", "the project's map audit settings file")
	card := flags.String("card", "", "accept: the card's file name")
	report := flags.String("report", "", "accept: the file of report lines, or - for standard input")
	skip := flags.String("skip", "", "next: card file names to leave out, comma separated")
	mapCheck := flags.String("map-check", "map-check", "next: the map-check program")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	var code int
	var err error
	switch settings, loadErr := mapaudit.LoadSettings(*settingsFile); {
	case args[0] != "accept" && args[0] != "next":
		err = fmt.Errorf("unknown command %q\n%s", args[0], usage)
	case loadErr != nil:
		err = loadErr
	case args[0] == "accept":
		code, err = accept(*root, settings, *card, *report, stdin, out)
	default:
		code, err = next(*root, settings, strings.Split(*skip, ","), *mapCheck, out)
	}
	if err != nil {
		fmt.Fprintf(errs, "map-audit: %v\n", err)
		return 2
	}
	return code
}

// accept prints `acceptance check: ok`, or one line for each failure.
func accept(root string, s mapaudit.Settings, card, report string, stdin io.Reader, out io.Writer) (int, error) {
	if card == "" || report == "" {
		return 0, fmt.Errorf("accept needs --card and --report")
	}
	var text []byte
	var err error
	if report == "-" {
		text, err = io.ReadAll(stdin)
	} else {
		text, err = os.ReadFile(report)
	}
	if err != nil {
		return 0, err
	}
	verdict, err := mapaudit.Verify(root, s, card, string(text))
	if err != nil {
		return 0, err
	}
	for _, line := range append(prefixed("the audit must stop: ", verdict.Stop), verdict.Failures...) {
		fmt.Fprintln(out, line)
	}
	if !verdict.Ok() {
		return 1, nil
	}
	fmt.Fprintln(out, "acceptance check: ok")
	return 0, nil
}

func prefixed(prefix string, lines []string) []string {
	found := make([]string, len(lines))
	for i, line := range lines {
		found[i] = prefix + line
	}
	return found
}

// next prints the first card of map-check's queue that is neither protected nor skipped.
func next(root string, s mapaudit.Settings, skip []string, mapCheck string, out io.Writer) (int, error) {
	listed, err := exec.Command(mapCheck, "queue", "--json", "--root", root).Output()
	if err != nil {
		return 0, fmt.Errorf("%s queue failed: %w", mapCheck, err)
	}
	var entries []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(listed, &entries); err != nil {
		return 0, fmt.Errorf("%s queue gave no card list: %w", mapCheck, err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	name, ok := mapaudit.Next(names, s, skip)
	if !ok {
		fmt.Fprintln(out, "no card to audit")
		return 1, nil
	}
	fmt.Fprintln(out, name)
	return 0, nil
}
