package githooks

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// eventWriter starts every line with the event's name, unless the line already does.
type eventWriter struct {
	to      io.Writer
	prefix  []byte
	pending []byte
}

func newEventWriter(to io.Writer, event string) *eventWriter {
	return &eventWriter{to: to, prefix: []byte(event + ": ")}
}

func (w *eventWriter) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		end := bytes.IndexByte(w.pending, '\n')
		if end < 0 {
			return len(p), nil
		}
		w.line(w.pending[:end+1])
		w.pending = w.pending[end+1:]
	}
}

// line writes one whole line. A failed write is not the hook's failure: there is nowhere left to say it.
func (w *eventWriter) line(line []byte) {
	if !bytes.HasPrefix(line, w.prefix) {
		line = append(bytes.Clone(w.prefix), line...)
	}
	_, _ = w.to.Write(line)
}

// flush ends a line left without its newline.
func (w *eventWriter) flush() {
	if len(w.pending) > 0 {
		w.line(append(w.pending, '\n'))
		w.pending = nil
	}
}

func (w *eventWriter) say(format string, a ...any) {
	w.flush()
	fmt.Fprintf(w, format+"\n", a...)
}

// outputWait is how long a program's output is still read after it has ended, when something it left running holds it.
const outputWait = 5 * time.Second

// program runs argv in dir, its output through the event's writer. env nil is this process's environment.
func (w *eventWriter) program(dir string, env, argv []string) error {
	cmd := command.New(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = w, w
	cmd.WaitDelay = outputWait
	err := cmd.Run()
	w.flush()
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil // returned only for a program that succeeded
	}
	return err
}
