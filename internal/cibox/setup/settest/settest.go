// Package settest is a box for the set-up's tests: files kept in memory with their owner and mode, commands answered
// by a few rules, and every effect recorded in order.
package settest

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"
)

// File is a file on the fake box.
type File struct {
	Data         []byte
	Owner, Group string
	Mode         fs.FileMode
}

// Event is one effect: a file written (Path, Text, Owner, Group, Mode), a command run (Argv), or a line said (Text).
type Event struct {
	Kind         string // "write", "run" or "say"
	Path, Text   string
	Owner, Group string
	Mode         fs.FileMode
	Argv         []string
}

// Host is a fake box.
type Host struct {
	Files  map[string]*File
	Users  map[string]bool
	Events []Event
	// Answer, when it says ok, is a command's result in place of the built-in rules.
	Answer func(argv []string) (code int, out string, ok bool)
	// ReadFails and WriteFails make a path unreadable or unwritable.
	ReadFails, WriteFails map[string]error
	Slept                 int
	// FailAt, when above 0, fails the Nth effect (a command or a write, counted from 1 and only while Counting) with a refusal.
	FailAt   int
	Counting bool
	Counted  int
	// Clock is the time Now gives; a test sets it, and a Run that takes long moves it by Elapse.
	Clock time.Time
	// Limits are the time limits RunWithin was given, in order.
	Limits []time.Duration
	// Elapse, when set, is how long each command takes on the clock.
	Elapse time.Duration
}

// New is an empty box.
func New() *Host {
	return &Host{Clock: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), Files: map[string]*File{}, Users: map[string]bool{"root": true}, ReadFails: map[string]error{}, WriteFails: map[string]error{}}
}

var errInjected = errors.New("injected failure")

func (h *Host) fails() bool {
	if !h.Counting {
		return false
	}
	h.Counted++
	return h.FailAt == h.Counted
}

// RunWithin is Run, noting the limit; a command that takes more than its limit on the clock is a timeout (124).
func (h *Host) RunWithin(argv []string, limit time.Duration) (int, string) {
	h.Limits = append(h.Limits, limit)
	code, out := h.Run(argv)
	if h.Elapse > limit {
		return 124, "timed out"
	}
	return code, out
}

// Now is the clock, moved by every command by Elapse.
func (h *Host) Now() time.Time { return h.Clock }

// Run answers a few commands the set-up relies on; any other succeeds with no output.
func (h *Host) Run(argv []string) (int, string) {
	h.Events = append(h.Events, Event{Kind: "run", Argv: append([]string{}, argv...)})
	h.Clock = h.Clock.Add(h.Elapse)
	if h.fails() {
		return 1, errInjected.Error()
	}
	if h.Answer != nil {
		if code, out, ok := h.Answer(argv); ok {
			return code, out
		}
	}
	last := argv[len(argv)-1]
	switch strings.Join(argv[:min(2, len(argv))], " ") {
	case "id " + last:
		if h.Users[last] {
			return 0, ""
		}
		return 1, "no such user"
	case "useradd --system":
		h.Users[last] = true
	case "stat -c":
		if argv[2] == "%U:%G %a" {
			f, ok := h.Files[last]
			if !ok {
				return 1, "no such file"
			}
			return 0, fmt.Sprintf("%s:%s %o\n", orRoot(f.Owner), orRoot(f.Group), f.Mode)
		}
		return 1, "no such file"
	case "mv -f":
		if f, ok := h.Files[argv[2]]; ok {
			h.Files[last] = f
			delete(h.Files, argv[2])
		}
	case "rm -f":
		delete(h.Files, last)
	case "test -e", "test -f", "test -d":
		if !h.exists(last) {
			return 1, ""
		}
	case "passwd -S":
		return 0, "root L 2026-12-20 0 99999 7 -1\n"
	}
	return 0, ""
}

// exists is whether a file, or a folder some file is in, is there; "" is nothing, as to a real shell.
func (h *Host) exists(path string) bool {
	if path == "" {
		return false
	}
	for name := range h.Files {
		if name == path || strings.HasPrefix(name, path+"/") {
			return true
		}
	}
	return false
}

func orRoot(s string) string {
	if s == "" {
		return "root"
	}
	return s
}

// Read is the file's content.
func (h *Host) Read(path string) ([]byte, error) {
	if err := h.ReadFails[path]; err != nil {
		return nil, err
	}
	f, ok := h.Files[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return append([]byte{}, f.Data...), nil
}

// Write keeps the file with its owner and mode.
func (h *Host) Write(path string, data []byte, spec setup.Spec) error {
	h.Events = append(h.Events, Event{Kind: "write", Path: path, Text: string(data), Owner: spec.Owner, Group: spec.Group, Mode: spec.Mode})
	if h.fails() {
		return errInjected
	}
	if err := h.WriteFails[path]; err != nil {
		return err
	}
	if spec.Was != nil {
		now := h.Files[path]
		if now == nil || !bytes.Equal(now.Data, *spec.Was) {
			return fmt.Errorf("%s changed since it was read; nothing written", path)
		}
	}
	owner, group := orRoot(spec.Owner), spec.Group
	if group == "" {
		group = owner
	}
	h.Files[path] = &File{Data: append([]byte{}, data...), Owner: owner, Group: group, Mode: spec.Mode}
	return nil
}

// Say records the line.
func (h *Host) Say(line string) { h.Events = append(h.Events, Event{Kind: "say", Text: line}) }

// Sleep counts the wait and does not take it.
func (h *Host) Sleep(time.Duration) { h.Slept++ }

// Said is every line said.
func (h *Host) Said() []string {
	var lines []string
	for _, e := range h.Events {
		if e.Kind == "say" {
			lines = append(lines, e.Text)
		}
	}
	return lines
}

// Commands are the commands run, each as one line.
func (h *Host) Commands() []string {
	var lines []string
	for _, e := range h.Events {
		if e.Kind == "run" {
			lines = append(lines, strings.Join(e.Argv, " "))
		}
	}
	return lines
}

// Writes are the paths written, in order.
func (h *Host) Writes() []string {
	var paths []string
	for _, e := range h.Events {
		if e.Kind == "write" {
			paths = append(paths, e.Path)
		}
	}
	return paths
}

// Text is a file's content, "" when it is absent.
func (h *Host) Text(path string) string {
	if f, ok := h.Files[path]; ok {
		return string(f.Data)
	}
	return ""
}

// Snapshot is every file with its owner and mode, for comparing a box before and after.
func (h *Host) Snapshot(paths ...string) string {
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		if f, ok := h.Files[p]; ok {
			b.WriteString(p + " " + f.Owner + ":" + f.Group + " " + strconv.FormatUint(uint64(f.Mode), 8) + " " + string(f.Data) + "\n")
		} else {
			b.WriteString(p + " absent\n")
		}
	}
	return b.String()
}

// Fetch is the pinned programs by name; one that is missing, or listed in Fails, cannot be had.
type Fetch struct {
	Programs     map[string][]byte
	Fails        map[string]error
	Archive      []byte
	CaddyArchive []byte
	Asked        []string
}

// Program is the program's bytes.
func (f *Fetch) Program(name string) ([]byte, error) {
	f.Asked = append(f.Asked, name)
	if err := f.Fails[name]; err != nil {
		return nil, err
	}
	data, ok := f.Programs[name]
	if !ok {
		return nil, fmt.Errorf("no pinned %s", name)
	}
	return data, nil
}

// Nats is the nats-server archive.
func (f *Fetch) Nats() ([]byte, error) {
	if f.Archive == nil {
		return nil, errors.New("no archive")
	}
	return f.Archive, nil
}

// Caddy is the pages server's archive.
func (f *Fetch) Caddy() ([]byte, error) {
	if f.CaddyArchive == nil {
		return nil, errors.New("no caddy archive")
	}
	return f.CaddyArchive, nil
}
