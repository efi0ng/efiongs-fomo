package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/enroll"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/fill"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
)

// computerOutside is what the computer commands reach beyond this computer's files; a test gives its own.
type computerOutside struct {
	Tailnet tailnet.Reader
	SSH     remote.Runner
	Fetch   func(url string) ([]byte, error)
	// Hidden asks for a value on the terminal without showing it.
	Hidden func(prompt string) ([]byte, error)
}

var realComputer = computerOutside{Tailnet: tailnet.Local{}, SSH: remote.SSH{}, Fetch: launcher.HTTPFetch, Hidden: hiddenPrompt}

func hiddenPrompt(prompt string) ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, usageError("with no terminal to ask on, the value comes from --from FILE")
	}
	fmt.Fprint(os.Stderr, prompt)
	value, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return value, err
}

// words is a flag given any number of times.
type words []string

func (w *words) String() string     { return strings.Join(*w, ",") }
func (w *words) Set(v string) error { *w = append(*w, v); return nil }

const computerUsage = "computer takes set-up [--name NAME] [--checkout PROJECT=PATH]... [--take NAME]...; " +
	"add NAME agent=U... monitor=U... owner=U... driver=U... \"ssh=KEY\" [age=age1...]; remove NAME; " +
	"set FILE [NAME] [--from FILE]; import [--replace NAME]... [--plain NAME]... [--key NAME]...; status; check [DIR]; recovery-key FILE; " +
	"and --box (no argument is shown: one may be a secret)"

// computerCommand runs `ci-box computer`. No refusal repeats an argument: a value may be given by mistake.
func computerCommand(args []string, out io.Writer, outside computerOutside) error {
	wrong := usageError(computerUsage)
	if len(args) == 0 {
		return wrong
	}
	verb := args[0]
	flags := flag.NewFlagSet("computer "+verb, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var name, from *string
	var checkouts, take, replace, plain, keys words
	var file *string
	most, least := 0, 0
	switch verb {
	case "set-up":
		name = flags.String("name", "", "this computer's name in the list (default: its host name)")
		flags.Var(&checkouts, "checkout", "where a project's copy is here, as PROJECT=PATH")
		flags.Var(&take, "take", "take the repository's value of this name (`all`: of every one)")
		file = boxFlag(flags)
	case "add":
		most, least, file = len(args), 1, boxFlag(flags)
	case "remove":
		most, least, file = 1, 1, boxFlag(flags)
	case "set":
		from = flags.String("from", "", "the file that holds the new value")
		most, least, file = 2, 1, boxFlag(flags)
	case "import":
		flags.Var(&replace, "replace", "put this computer's value of this name in the repository (`all`: of every one)")
		flags.Var(&keys, "key", "a file of the keys folder to take")
		flags.Var(&plain, "plain", "a name new to the readable settings/ that holds no secret (`all`: every one)")
		file = boxFlag(flags)
	case "status":
		file = boxFlag(flags)
	case "check":
		most = 1
	case "recovery-key":
		most, least = 1, 1
	default:
		return wrong
	}
	given, err := positional(flags, args[1:])
	if err != nil || len(given) > most || len(given) < least {
		return wrong
	}
	switch verb {
	case "check":
		return checkSecrets(append(given, ".")[0], out)
	case "recovery-key":
		return recoveryKey(given[0], out)
	}

	box, boxFile, err := computerBox(*file)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	deps := fill.Deps{
		Box: box, BoxFile: boxFile, Where: cibox.Where{Root: box.Root, Environ: os.Environ(), Home: home, GOOS: runtime.GOOS},
		Dir: ".", Out: out, Upstream: upstream(box.Root), Fetch: outside.Fetch,
	}
	enrolment := enroll.Deps{
		Box: box, Where: deps.Where, Tailnet: outside.Tailnet, SSH: outside.SSH, Out: out,
		BoxFile: boxFile, Dir: deps.Dir, Upstream: deps.Upstream, Fetch: outside.Fetch,
		DevPods: func() (string, error) {
			computer, err := devPodComputer(box, out)
			if err != nil {
				return "", err
			}
			return computer.Write("")
		},
	}
	ctx, stop := interrupt.Context()
	defer stop()
	switch verb {
	case "set-up":
		err = setUpComputer(ctx, enrolment, *name, checkouts, take)
	case "add":
		err = enroll.Add(ctx, enrolment, given)
	case "remove":
		err = fill.Remove(ctx, deps, given[0])
	case "set":
		err = setValue(ctx, deps, given, *from, outside.Hidden)
	case "import":
		err = fill.Import(ctx, deps, fill.ImportOptions{Replace: replace, Plain: plain, Keys: keys})
	case "status":
		err = fill.Status(ctx, deps)
	}
	if errors.Is(err, enroll.ErrRefused) {
		return errReported
	}
	return err
}

// computerBox is the box and the absolute path of its file.
func computerBox(given string) (*cibox.Box, string, error) {
	box, err := openBox(given, "")
	if err != nil {
		return nil, "", err
	}
	file, err := cibox.BoxFilePath(given)
	if err == nil {
		file, err = filepath.Abs(file)
	}
	return box, file, err
}

func setUpComputer(ctx context.Context, d enroll.Deps, name string, checkouts, take words) error {
	if name == "" {
		host, err := os.Hostname()
		if err != nil || enroll.DefaultName(host) == "" {
			return usageError("this computer's host name gives no name: use --name")
		}
		name = enroll.DefaultName(host)
	}
	options := fill.Options{Name: name, Take: take, Checkouts: map[string]string{}}
	for _, given := range checkouts {
		project, path, ok := strings.Cut(given, "=")
		if !ok || project == "" || path == "" {
			return usageError("--checkout takes PROJECT=PATH")
		}
		options.Checkouts[project] = path
	}
	return enroll.SetUp(ctx, d, options)
}

// setValue takes the new value from the file --from names, else asks for it without showing it. A whole file comes from
// --from alone.
func setValue(ctx context.Context, d fill.Deps, given []string, from string, hidden func(string) ([]byte, error)) error {
	target := fill.Target{File: given[0]}
	if len(given) > 1 {
		target.Name = given[1]
	}
	if strings.Contains(target.Name, "=") {
		return usageError("a value is never an argument: set takes FILE NAME, and the value from --from FILE or a hidden prompt")
	}
	return fill.Set(ctx, d, target, func() ([]byte, error) {
		switch {
		case from != "":
			data, err := os.ReadFile(from)
			if err != nil {
				return nil, errors.New("the file --from names cannot be read")
			}
			return data, nil
		case !target.IsEnv():
			return nil, usageError("a whole file comes from --from FILE")
		}
		return hidden("new value (not shown): ")
	})
}

// checkSecrets is the check a commit and GitHub run on the ops repository: nothing below secrets/ is readable.
func checkSecrets(dir string, out io.Writer) error {
	found, checked, err := opsrepo.Check(dir)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		if checked == 0 {
			fmt.Fprintf(out, "there is no file below %s/ to check\n", opsrepo.Secrets)
		} else {
			fmt.Fprintf(out, "every file below %s/ is wholly encrypted (%d checked)\n", opsrepo.Secrets, checked)
		}
		return nil
	}
	slices.Sort(found)
	for _, line := range found {
		fmt.Fprintln(out, line)
	}
	return errReported
}
