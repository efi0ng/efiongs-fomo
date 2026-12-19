package answer

import (
	"bytes"
	"io"
	"sync"

	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// secretSet is every secret value the job holds: the review's keys and the progress link. Everything said, posted or kept is
// cleaned with it. A multi-line key is removed whole and line by line.
type secretSet struct {
	mu   sync.Mutex
	list []string
}

func (s *secretSet) add(values ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, values...)
}

func (s *secretSet) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.list...)
}

func (s *secretSet) clean(text string) string { return scrub.Text(text, s.all()...) }

// lineWriter passes on what is written to it a whole line at a time, with the secrets removed: a secret never splits across
// two writes of a tool's output.
type lineWriter struct {
	out     io.Writer
	secrets *secretSet
	rest    []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.rest = append(w.rest, p...)
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := w.rest[:i+1]
		if _, err := w.out.Write(scrub.Bytes(line, w.secrets.all()...)); err != nil {
			return len(p), err
		}
		w.rest = w.rest[i+1:]
	}
}

// Flush writes the last line, which may have no newline.
func (w *lineWriter) Flush() error {
	if len(w.rest) == 0 {
		return nil
	}
	_, err := w.out.Write(scrub.Bytes(w.rest, w.secrets.all()...))
	w.rest = nil
	return err
}
