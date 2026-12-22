package logins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

const (
	claudeFile     = cibox.DefaultClaudeTokenFile // one name with dev-pod-settings' default
	claudeLifetime = 365 * 24 * time.Hour         // `claude setup-token` makes a year-long token (the owner's trial, 2026-12-11)
	claudeWidth    = 400                          // columns: a 108-character token must not wrap in the output the token is read from
	outputLimit    = 1 << 20
	// releaseWait bounds the end of a run once claude has stopped: closing its terminal and reading what is left of its output. A
	// process left attached to the terminal cannot hold the sign-in longer.
	releaseWait = 5 * time.Second
)

// claudeRecord is claude.json: the token `claude setup-token` printed and when it was saved (Unix seconds).
type claudeRecord struct {
	Token   string `json:"token"`
	SavedAt int64  `json:"saved_at"`
}

var (
	tokenShape = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}`)
	// wholeToken is a token with the character after it printed, so the output holds all of it.
	wholeToken = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}[^A-Za-z0-9_-]`)
)

// claudeToken is the last token in what `claude setup-token` printed, "" when it printed none.
func claudeToken(output []byte) string {
	found := tokenShape.FindAll(output, -1)
	if len(found) == 0 {
		return ""
	}
	return string(found[len(found)-1])
}

// cleanEnv is the environment without the CLAUDE* and ANTHROPIC* variables: another login's token in them would be used in place
// of the one this sign-in makes.
func cleanEnv(environ []string) []string {
	kept := make([]string, 0, len(environ))
	for _, line := range environ {
		name, _, _ := strings.Cut(line, "=")
		if upper := strings.ToUpper(name); strings.HasPrefix(upper, "CLAUDE") || strings.HasPrefix(upper, "ANTHROPIC") {
			continue
		}
		kept = append(kept, line)
	}
	return kept
}

// errNoClaude is that Claude Code is not installed where this monitor can find it.
var errNoClaude = errors.New("claude is not installed")

// findClaude is the claude program: on the path, else where its installer puts it (a window started from the desktop has the
// short path, without the user's own folders).
func findClaude() (string, error) {
	if path, err := exec.LookPath("claude"); err == nil {
		return path, nil
	}
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidates := []string{"/opt/homebrew/bin/claude", "/usr/local/bin/claude"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append([]string{filepath.Join(home, ".local", "bin", name), filepath.Join(home, ".claude", "local", name)}, candidates...)
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", errNoClaude
}

// tokenWatch keeps the first outputLimit bytes of the output as it arrives and drops the rest, so a program that prints without
// end cannot fill memory. seen closes once a whole token is in what it keeps.
type tokenWatch struct {
	mu   sync.Mutex
	buf  []byte
	seen chan struct{}
}

func newTokenWatch() *tokenWatch { return &tokenWatch{seen: make(chan struct{})} }

func (w *tokenWatch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if room := outputLimit - len(w.buf); room > 0 && len(p) > 0 {
		w.buf = append(w.buf, p[:min(room, len(p))]...)
		if !w.found() && wholeToken.Match(w.buf) {
			close(w.seen)
		}
	}
	return len(p), nil
}

// found is whether seen is closed.
func (w *tokenWatch) found() bool {
	select {
	case <-w.seen:
		return true
	default:
		return false
	}
}

func (w *tokenWatch) bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buf...)
}

// await waits until the program ends, a whole token is printed or ctx ends; in the last two it stops the program and waits for
// that. claude setup-token does not end after it prints its token, so the token is the end of a sign-in.
func await(ctx context.Context, out *tokenWatch, ended <-chan struct{}, stop func()) {
	select {
	case <-ended:
		return
	case <-out.seen:
	case <-ctx.Done():
	}
	stop()
	<-ended
}

// result is a run's output and error: a token is a success however the program ended (one that ends the output is whole once
// the program has), else ctx's end, else err.
func result(ctx context.Context, out *tokenWatch, err error) ([]byte, error) {
	output := out.bytes()
	switch {
	case claudeToken(output) != "":
		return output, nil
	case ctx.Err() != nil:
		return output, ctx.Err()
	}
	return output, err
}

// Runner runs `claude setup-token` out of sight until it prints a token, ends or ctx ends, and gives what it printed. Never log that.
type Runner func(ctx context.Context) ([]byte, error)

func (s *Service) saveClaude(token string) error {
	data, err := json.MarshalIndent(claudeRecord{Token: token, SavedAt: s.Now().Unix()}, "", " ")
	if err != nil {
		return errors.New("the token could not be encoded")
	}
	return privatefile.Write(filepath.Join(s.Dir, claudeFile), data)
}

// loadClaude reads claude.json: found is false for a missing, damaged or empty file (the next sign-in replaces it);
// readable is false when the file is there and cannot be read.
func (s *Service) loadClaude() (rec claudeRecord, found, readable bool) {
	data, err := os.ReadFile(filepath.Join(s.Dir, claudeFile))
	if errors.Is(err, os.ErrNotExist) {
		return rec, false, true
	}
	if err != nil {
		return rec, false, false
	}
	if json.Unmarshal(data, &rec) != nil || rec.Token == "" {
		return claudeRecord{}, false, true
	}
	return rec, true, true
}

// signInClaude runs the sign-in and keeps the token it printed; any other end keeps the old token, and says why in words that
// hold none of the output. It returns those words, "" when the new token is saved.
func (s *Service) signInClaude() string {
	ctx, cancel := context.WithTimeout(context.Background(), s.ClaudeWait)
	defer cancel()
	output, err := s.RunClaude(ctx)
	token := claudeToken(output)
	switch {
	case errors.Is(err, errNoClaude):
		return "Claude Code isn't installed on this computer."
	case err == nil && token != "": // saved below, though the limit may have come meanwhile
	case ctx.Err() != nil:
		return "The sign-in ran for " + s.ClaudeWait.String() + " and was stopped."
	case err != nil:
		return "Claude Code's sign-in ended with an error."
	case token == "":
		return "Claude Code's sign-in ended without a token."
	}
	if s.saveClaude(token) != nil {
		return "The token could not be saved."
	}
	return ""
}
