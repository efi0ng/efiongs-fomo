// progress keeps a plan's progress log: one note at a time, written with a header and scanned for secrets, read back in
// time order, and shared as a 24-hour link. The log is a folder of objects in the project's bucket; the project's
// factory.toml names the bucket's config files in its [progress] table.
//
// Exit 0: written or printed. Exit 1: refused or not written. Exit 2: a wrong command line or unusable settings.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/progresslog"
)

const usage = `usage: progress append --step KEY --role ROLE [--plan SLUG] [--checkout WORKTREE] [--model M] [--config FILE] [--secrets-file FILE]... < text
       progress show PLAN [--session ID] [--config FILE] [--secrets-file FILE]...
       progress link PLAN [--config FILE] [--secrets-file FILE]...
       progress --version
append writes one note (the text is read from stdin) and prints its key. show prints the plan's notes in time order. link
stores the log as one snapshot and prints a 24-hour link to it (nothing when the plan has no notes).
--config: the project's factory.toml (default: the nearest one upward from the checkout, else from here); its [progress] table
names the bucket config files. --secrets-file: a file holding the key values (repeatable); it replaces only the files SECRETS_FILES names: the Factory's secrets folder, the current folder's .env, SETTINGS_FILE and the process environment are still read (a later one wins).
A relay token (FOMO_PROGRESS_TOKEN_FILE) sends the note through cistore instead of a bucket key.`

// suiteVersion is the efiongs-fomo version in build info, as the other tools say it.
func suiteVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	return fmt.Sprintf("progress v%s (efiongs-fomo %s)", Version, suiteVersion(info, ok))
}

// app holds what a run needs from outside, so a test can give it fakes.
type app struct {
	out, errs io.Writer
	stdin     io.Reader
	environ   []string
	home      string
	scanner   progresslog.Scanner
	procs     progresslog.ProcTable
	pid       int
	nowMS     func() int64
	rand      func() string
	// open is the bucket a config file names.
	open func(configFile string, secrets []string) (progresslog.Bucket, error)
}

func main() {
	home, _ := os.UserHomeDir()
	a := &app{out: os.Stdout, errs: os.Stderr, stdin: os.Stdin, environ: os.Environ(), home: home, scanner: progresslog.Gitleaks{},
		procs: progresslog.SystemTable(), pid: os.Getpid(), nowMS: func() int64 { return time.Now().UnixMilli() }, rand: randomHex}
	a.open = func(configFile string, secrets []string) (progresslog.Bucket, error) {
		return progresslog.OpenBucket(configFile, secrets, a.environ, a.home)
	}
	os.Exit(a.run(os.Args[1:]))
}

func (a *app) getenv(name string) string {
	for _, kv := range a.environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}

func (a *app) run(args []string) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(a.out, versionLine())
		return 0
	}
	commands := map[string]func([]string) error{"append": a.append, "show": a.show, "link": a.link}
	run, ok := commands[firstOr(args, "")]
	if !ok {
		fmt.Fprintln(a.errs, usage)
		return 2
	}
	err := run(args[1:])
	var uerr progresslog.UsageError
	var refused progresslog.Refused
	switch {
	case err == nil:
		return 0
	case errors.As(err, &uerr):
		fmt.Fprintln(a.errs, "progress: "+uerr.Msg)
		return 2
	case errors.As(err, &refused):
		fmt.Fprintln(a.errs, "progress: "+refused.Why)
		return 1
	default:
		fmt.Fprintln(a.errs, "progress: "+strings.Join(strings.Fields(err.Error()), " "))
		return 1
	}
}

func firstOr(args []string, def string) string {
	if len(args) > 0 {
		return args[0]
	}
	return def
}

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// flags is what every command takes.
type flags struct {
	fs      *flag.FlagSet
	config  string
	secrets stringList
}

func newFlags(name string) *flags {
	f := &flags{fs: flag.NewFlagSet(name, flag.ContinueOnError)}
	f.fs.SetOutput(io.Discard)
	f.fs.StringVar(&f.config, "config", "", "")
	f.fs.Var(&f.secrets, "secrets-file", "")
	return f
}

// parse reads args with flags allowed anywhere among the positionals (the flag package stops at the first one); want is
// how many positionals are required.
func (f *flags) parse(args []string, want int) ([]string, error) {
	var pos []string
	for {
		if err := f.fs.Parse(args); err != nil {
			return nil, progresslog.UsageError{Msg: f.fs.Name() + ": " + err.Error() + "\n" + usage}
		}
		if f.fs.NArg() == 0 {
			break
		}
		pos, args = append(pos, f.fs.Arg(0)), f.fs.Args()[1:]
	}
	if len(pos) != want {
		return nil, progresslog.UsageError{Msg: f.fs.Name() + ": wrong number of arguments\n" + usage}
	}
	return pos, nil
}

// settings is the [progress] table of the project's factory.toml: --config, else the nearest one upward from dir.
func (f *flags) settings(dir string) (progresslog.Settings, error) {
	file, err := agentconf.Find(f.config, dir)
	if err != nil {
		return progresslog.Settings{}, progresslog.UsageError{Msg: err.Error()}
	}
	return progresslog.LoadSettings(file)
}

func (a *app) append(args []string) error {
	f := newFlags("append")
	var r progresslog.Request
	f.fs.StringVar(&r.Step, "step", "", "")
	f.fs.StringVar(&r.Role, "role", "", "")
	f.fs.StringVar(&r.Plan, "plan", "", "")
	f.fs.StringVar(&r.Checkout, "checkout", ".", "")
	f.fs.StringVar(&r.Model, "model", "", "")
	if _, err := f.parse(args, 0); err != nil {
		return err
	}
	if r.Step == "" || r.Role == "" {
		return progresslog.UsageError{Msg: "append: --step and --role are needed\n" + usage}
	}
	// The settings are the working folder's project, not the checkout's: a Factory plan's worktree is another project's.
	settings, err := f.settings(".")
	if err != nil {
		return err
	}
	text, err := io.ReadAll(io.LimitReader(a.stdin, 1<<20))
	if err != nil {
		return errors.New("the text cannot be read from standard input")
	}
	r.Text = string(text)
	w := progresslog.Writer{Scanner: a.scanner, Getenv: a.getenv, Procs: a.procs, Pid: a.pid, Git: git, NowMS: a.nowMS, Rand: a.rand}
	if w.Sink, w.Relay, err = a.route(settings, f.secrets); err != nil {
		return err
	}
	res, err := w.Append(context.Background(), r)
	if err != nil {
		return err
	}
	if res.Redacted > 0 {
		fmt.Fprintf(a.errs, "progress: redacted %d possible secret(s) in the entry before writing it\n", res.Redacted)
	}
	fmt.Fprintln(a.out, res.Key)
	if o := res.Relay; o != nil {
		if o.Waiting > 0 {
			fmt.Fprintf(a.errs, "progress: %d entry(ies) wait in the spool and are sent by the next append (%s)\n", o.Waiting, o.Reason)
		}
		if o.Refused > 0 {
			fmt.Fprintf(a.errs, "progress: the relay refused %d entry(ies): they are in the spool's refused/ folder\n", o.Refused)
		}
	}
	if res.RefusedForGood {
		return progresslog.Refused{Why: "the relay refused this entry for good: it is not in the log"}
	}
	return nil
}

// route is where a note goes: the pod's spool folder where it exists, else the relay's spool beside the session's token
// (sent through cistore), else the bucket with the writing key. A pod and a token never need a bucket key.
func (a *app) route(s progresslog.Settings, secrets []string) (progresslog.Sink, *progresslog.Relay, error) {
	if folder := s.SpoolFolder(); folder != "" {
		return progresslog.Spool{Folder: folder}, nil, nil
	}
	if token := a.getenv("FOMO_PROGRESS_TOKEN_FILE"); token != "" {
		r := progresslog.Relay{TokenFile: token, Cistore: s.Cistore, Scanner: a.scanner}
		return r.Spool(), &r, nil
	}
	b, err := a.open(s.Write, secrets)
	if err != nil {
		return nil, nil, err
	}
	return progresslog.Store{Bucket: b, Folder: s.Folder}, nil, nil
}

func (a *app) show(args []string) error {
	f := newFlags("show")
	session := f.fs.String("session", "", "")
	pos, err := f.parse(args, 1)
	if err != nil {
		return err
	}
	if !progresslog.ValidSlug(pos[0]) {
		return progresslog.Refused{Why: "'" + pos[0] + "' is not a plan name"}
	}
	settings, err := f.settings(".")
	if err != nil {
		return err
	}
	b, err := a.open(settings.Read, f.secrets)
	if err != nil {
		return err
	}
	text, err := progresslog.Store{Bucket: b, Folder: settings.Folder}.Compose(context.Background(), pos[0], *session)
	if err != nil {
		return err
	}
	_, err = a.out.Write(text)
	return err
}

func (a *app) link(args []string) error {
	f := newFlags("link")
	pos, err := f.parse(args, 1)
	if err != nil {
		return err
	}
	if !progresslog.ValidSlug(pos[0]) {
		return progresslog.Refused{Why: "'" + pos[0] + "' is not a plan name"}
	}
	settings, err := f.settings(".")
	if err != nil {
		return err
	}
	b, err := a.open(settings.Write, f.secrets)
	if err != nil {
		return err
	}
	url, err := progresslog.Store{Bucket: b, Folder: settings.Folder}.Snapshot(context.Background(), pos[0], a.nowMS)
	if err != nil {
		return err
	}
	if url != "" {
		fmt.Fprintln(a.out, url)
	}
	return nil
}

// git is git's trimmed output in dir, "" when it fails.
func git(dir string, args ...string) string {
	out, err := command.New("git", append([]string{"-C", filepath.Clean(dir)}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// randomHex is six hex digits: the random part of an entry's name.
func randomHex() string {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		panic("no randomness: " + err.Error())
	}
	return hex.EncodeToString(b)
}
