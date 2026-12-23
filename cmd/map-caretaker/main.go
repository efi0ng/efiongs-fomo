// map-caretaker judges a project's map caretaker with no model: the prompts and the commands the pod runs around the two passes,
// what the pass runs before it finishes, and the next card to audit.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

const usage = `usage: map-caretaker accept --settings FILE --card CARD --report FILE|-
       map-caretaker next --settings FILE [--skip CARD,CARD] [--map-check PROGRAM]
       map-caretaker prompt --settings FILE --card CARD [--program NAME]
       map-caretaker invariant-prompt --settings FILE --card CARD [--map-check PROGRAM] [--state FILE]
       map-caretaker submit --settings FILE --card CARD [--trial] [--base BRANCH] [--repo OWNER/NAME --client-id ID --key-file FILE] [--map-check PROGRAM] [--state FILE] [--out DIR] [--result FILE]
       map-caretaker run [flags] RUN_ID CARD  (the box's job; see the README)
       map-caretaker --version
   (each takes --root DIR; the pass's files come from the review session's REVIEW_* variables)`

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
	return fmt.Sprintf("map-caretaker v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

// args are the flags of every command.
type args struct {
	root, settings, card, report, skip, mapCheck, program string
	state, out, result, base, repo, clientID, keyFile     string
	trial                                                 bool
}

// run returns 0 when the command succeeded, 1 when its answer is no (a failed check, no card left, nothing finished), 2
// when it could not run.
func run(argv []string, stdin io.Reader, out, errs io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(errs, usage)
		return 2
	}
	if argv[0] == "--version" {
		fmt.Fprintln(out, versionLine())
		return 0
	}
	if argv[0] == "run" {
		return runJob(argv[1:], out, errs)
	}
	flags := flag.NewFlagSet("map-caretaker", flag.ContinueOnError)
	flags.SetOutput(errs)
	var a args
	flags.StringVar(&a.root, "root", ".", "the repository root")
	flags.StringVar(&a.settings, "settings", "", "the project's map caretaker settings file")
	flags.StringVar(&a.card, "card", "", "the card's file name")
	flags.StringVar(&a.report, "report", "", "accept: the file of report lines, or - for standard input")
	flags.StringVar(&a.skip, "skip", "", "next: card file names to leave out, comma separated")
	flags.StringVar(&a.mapCheck, "map-check", "map-check", "the map-check program")
	flags.StringVar(&a.program, "program", "map-caretaker", "prompt: the name the pass runs this tool by")
	flags.StringVar(&a.state, "state", "", "the judged first pass the prompt command saves (default: map-caretaker-state.json in $REVIEW_OUT)")
	flags.StringVar(&a.out, "out", "", "where the decisions, a trial's text and the result go (default $REVIEW_OUT)")
	flags.StringVar(&a.result, "result", "", "submit: the result file (default map-caretaker-result.json in --out)")
	flags.StringVar(&a.base, "base", "", "submit: the branch the pull request is for (default the review session's base)")
	flags.StringVar(&a.repo, "repo", "", "submit: OWNER/NAME (default origin's)")
	flags.StringVar(&a.clientID, "client-id", "", "submit: the GitHub App's client id")
	flags.StringVar(&a.keyFile, "key-file", "", "submit: the App's key file; its text is never printed")
	flags.BoolVar(&a.trial, "trial", false, "submit: commit locally and write the text, push and open nothing")
	if err := flags.Parse(argv[1:]); err != nil {
		return 2
	}
	commands := map[string]func(args, mapcaretaker.Settings, io.Reader, io.Writer) (int, error){
		"accept": accept, "next": next, "prompt": prompt, "invariant-prompt": invariantPrompt, "submit": submit,
	}
	command := commands[argv[0]]
	if command == nil {
		fmt.Fprintf(errs, "map-caretaker: unknown command %q\n%s\n", argv[0], usage)
		return 2
	}
	settings, err := mapcaretaker.LoadSettings(a.settings)
	var code int
	if err == nil {
		code, err = command(a, settings, stdin, out)
	}
	if err != nil {
		fmt.Fprintf(errs, "map-caretaker: %v\n", err)
		return 2
	}
	return code
}

// accept prints `acceptance check: ok`, or one line for each failure.
func accept(a args, s mapcaretaker.Settings, stdin io.Reader, out io.Writer) (int, error) {
	if a.card == "" || a.report == "" {
		return 0, fmt.Errorf("accept needs --card and --report")
	}
	var text []byte
	var err error
	if a.report == "-" {
		text, err = io.ReadAll(stdin)
	} else {
		text, err = os.ReadFile(a.report)
	}
	if err != nil {
		return 0, err
	}
	verdict, err := mapcaretaker.Verify(a.root, s, a.card, string(text))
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
func next(a args, s mapcaretaker.Settings, _ io.Reader, out io.Writer) (int, error) {
	listed, err := starter.New(a.mapCheck, "queue", "--json", "--root", a.root).Output()
	if err != nil {
		return 0, fmt.Errorf("%s queue failed: %w", a.mapCheck, err)
	}
	var entries []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(listed, &entries); err != nil {
		return 0, fmt.Errorf("%s queue gave no card list: %w", a.mapCheck, err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	name, ok := mapcaretaker.Next(names, s, strings.Split(a.skip, ","))
	if !ok {
		fmt.Fprintln(out, "no card to audit")
		return 1, nil
	}
	fmt.Fprintln(out, name)
	return 0, nil
}
