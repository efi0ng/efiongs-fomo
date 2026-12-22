package progresslog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Sink takes a finished note: false when the key is taken (nothing is written then).
type Sink interface {
	PutNew(ctx context.Context, key, text string) (bool, error)
}

// Spool is a folder of the relay's files, {"key","text"} as UTF-8 JSON, each named by its key's last part. A reader of the
// folder ignores names that start with a dot (a file being written).
type Spool struct{ Folder string }

func fileName(key string) string {
	return strings.TrimSuffix(key[strings.LastIndexByte(key, '/')+1:], ".md") + ".json"
}

// PutNew writes the file aside and links it into place, so a reader sees it whole or not at all and a file that is there
// already is never replaced.
func (s Spool) PutNew(_ context.Context, key, text string) (bool, error) {
	final := filepath.Join(s.Folder, fileName(key))
	if _, err := os.Lstat(final); err == nil {
		return false, nil
	}
	data := encode(Entry{Key: key, Text: text})
	if _, why := Check(data); why != "" {
		return false, Refused{"the entry cannot be sent: " + why}
	}
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		return false, errors.New("the spool folder cannot be made")
	}
	return create(final, data)
}

// Queued is the files waiting in the spool, oldest first (a name starts with its UTC ms).
func (s Spool) Queued() []string {
	names, _ := filepath.Glob(filepath.Join(s.Folder, "[0-9]*.json"))
	var files []string
	for _, n := range names {
		if info, err := os.Lstat(n); err == nil && info.Mode().IsRegular() {
			files = append(files, n)
		}
	}
	sort.Slice(files, func(i, j int) bool { return filepath.Base(files[i]) < filepath.Base(files[j]) })
	return files
}

// RefusedFolder is where a file the relay refused for good is kept.
const RefusedFolder = "refused"

// Relay sends a spool through `cistore progress FILE --token-file F`: for a session that holds a report-only job token and
// no bucket key. A name is the spool folder beside the token: the token changes with each session, the spool lives on.
type Relay struct {
	TokenFile string
	Cistore   []string // the program and its leading arguments; "cistore" when empty
	Scanner   Scanner
}

// Spool is the relay's folder, beside the token file.
func (r Relay) Spool() Spool {
	return Spool{filepath.Join(filepath.Dir(r.TokenFile), "progress-spool")}
}

// Outcome is what a send did.
type Outcome struct {
	Sent, Waiting, Refused int
	RefusedNames           []string // the files moved to refused/ by this send
	Reason                 string   // why the files that wait are still here, in words; never from cistore's output
}

const sendLimit = 60 * time.Second

// Exit statuses of `cistore progress` that mean something: 3 is a refusal that a retry cannot change, 1 not delivered.
const exitRefused = 3

// Send sends the spool oldest first: sent (exit 0) deletes the file; not delivered (exit 1, an expired token, a broker out
// of reach) keeps it and every newer one for the next send; refused for good (exit 3) moves only that file to refused/.
// Every file is scanned (redacted) first, so each uploader scans; a scan that cannot run keeps the file. What cistore
// prints is never shown.
func (r Relay) Send(ctx context.Context) Outcome {
	spool := r.Spool()
	files := spool.Queued()
	out := Outcome{Waiting: len(files)}
	if len(files) == 0 {
		return out
	}
	if info, err := os.Stat(r.TokenFile); err != nil || !info.Mode().IsRegular() {
		out.Reason = "this session has no relay token"
		return out
	}
	argv := r.Cistore
	if len(argv) == 0 {
		argv = []string{"cistore"}
	}
	for _, file := range files {
		if err := r.scanFile(ctx, file); err != nil {
			out.Reason = err.Error()
			return out
		}
		code, err := r.run(ctx, argv, file)
		switch {
		case err != nil:
			out.Reason = "cistore could not be run"
			return out
		case code == 0:
			os.Remove(file) // another sender may have finished the same file
		case code == exitRefused:
			_ = os.MkdirAll(filepath.Join(spool.Folder, RefusedFolder), 0o755)
			if os.Rename(file, filepath.Join(spool.Folder, RefusedFolder, filepath.Base(file))) == nil || !fileExists(file) {
				out.Refused++
			} else {
				// Still queued and refused for good: it stays counted, and a caller whose note it is hears of it.
				out.Reason = "a file the relay refused could not be moved to refused/"
				out.RefusedNames = append(out.RefusedNames, filepath.Base(file))
				continue
			}
			out.RefusedNames = append(out.RefusedNames, filepath.Base(file))
		case code == 1:
			out.Reason = "the relay did not take it (the token may have expired, or the broker is out of reach)"
			return out
		default:
			out.Reason = "cistore refused its arguments"
			return out
		}
		out.Waiting--
		if code == 0 {
			out.Sent++
		}
	}
	return out
}

func fileExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func (r Relay) run(ctx context.Context, argv []string, file string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	cmd := command.Context(ctx, argv[0], append(append([]string{}, argv[1:]...), "progress", file, "--token-file", r.TokenFile)...)
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	if exit := cmd.ProcessState; exit != nil && exit.ExitCode() > 0 {
		return exit.ExitCode(), nil
	}
	return 0, err
}

// scanFile redacts what gitleaks finds in a queued file's text before it is sent. A file that is not an entry is left for
// cistore to refuse; a scan that cannot run is an error.
func (r Relay) scanFile(ctx context.Context, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var e Entry
	if json.Unmarshal(data, &e) != nil || e.Text == "" {
		return nil
	}
	clean, found, err := r.Scanner.Scan(ctx, e.Text)
	if err != nil {
		return err
	}
	if found == 0 {
		return nil
	}
	e.Text = clean
	return replace(file, encode(e))
}

// encode is the file's body: not HTML-escaped and not ASCII-escaped, since an escaped "<" or accent is more bytes and the
// relay reads at most 32 KB.
func encode(e Entry) []byte {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(e)
	return bytes.TrimRight(body.Bytes(), "\n")
}

// aside writes data to a file of its own beside final, named for no other writer's.
func aside(final string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(final), "."+filepath.Base(final)+".*.part")
	if err != nil {
		return "", errors.New("a spool file cannot be written")
	}
	part := f.Name()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr != nil || cerr != nil {
		os.Remove(part)
		return "", errors.New("a spool file cannot be written")
	}
	return part, nil
}

// replace puts data at final whole or not at all: written aside, then renamed over the file there.
func replace(final string, data []byte) error {
	part, err := aside(final, data)
	if err != nil {
		return err
	}
	if err := os.Rename(part, final); err != nil {
		os.Remove(part)
		return errors.New("a spool file cannot be put in place")
	}
	return nil
}

// create puts data at final whole, unless a file is there: false then, and that file is untouched.
func create(final string, data []byte) (bool, error) {
	part, err := aside(final, data)
	if err != nil {
		return false, err
	}
	defer os.Remove(part)
	switch err := os.Link(part, final); {
	case err == nil:
		return true, nil
	case fileExists(final):
		return false, nil
	default:
		return false, errors.New("a spool file cannot be put in place")
	}
}
