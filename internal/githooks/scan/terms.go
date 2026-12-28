package scan

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// terms matches a project's private terms: plain text, any case, on any bytes. It says each place and term once.
type terms struct {
	say    func(format string, a ...any)
	words  []string
	lower  [][]byte
	said   map[string]bool
	passed bool
}

// loadTerms reads the list that AFT_DENYLIST or git's aft.denylist names. Its path is in no committed file and in no
// refusal.
func (s Scanner) loadTerms() (*terms, error) {
	const set = "set `git config aft.denylist <path>` (or AFT_DENYLIST) in this checkout"
	path := os.Getenv("AFT_DENYLIST")
	if path == "" {
		out, err := s.output("config", "--get", "aft.denylist")
		path = strings.TrimRight(out, "\r\n")
		if err != nil || path == "" {
			return nil, errors.New("no denylist: " + set)
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.Dir, path)
	}
	data, err := os.ReadFile(path)
	// A list saved as UTF-16 would match nothing.
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("denylist file is missing or unreadable: %s", set)
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff")) // or the first term would match nothing
	t := &terms{say: s.Say, said: map[string]bool{}, passed: true}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !slices.Contains(t.words, line) {
			t.words = append(t.words, line)
			t.lower = append(t.lower, bytes.ToLower([]byte(line)))
		}
	}
	if len(t.words) == 0 {
		return nil, errors.New("denylist has no terms: " + set)
	}
	return t, nil
}

// check refuses text that holds a term. label says where the text is, and never quotes it.
func (t *terms) check(label string, text []byte) {
	lower := bytes.ToLower(text)
	for i, word := range t.lower {
		if !bytes.Contains(lower, word) {
			continue
		}
		t.passed = false
		if line := fmt.Sprintf("refused: %s contains denylist term '%s'", printable(label), t.words[i]); !t.said[line] {
			t.said[line] = true
			t.say("%s", line)
		}
	}
}
