package progresslog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Refused is a note that was not written; its message says why in words and holds no part of the text.
type Refused struct{ Why string }

func (e Refused) Error() string { return e.Why }

// Redacted replaces each secret the scan finds.
const Redacted = "[REDACTED]"

const scanLimit = 60 * time.Second

// Gitleaks runs the external gitleaks on a text, read from standard input. The bucket keeps every object for months, so a
// secret that is stored cannot be removed: the scan is run on every note before it leaves the machine.
type Gitleaks struct {
	Program string // "gitleaks" when empty
}

// Scan is the text with each finding replaced by Redacted, and how many findings there were. A scan that cannot run is a
// Refused. gitleaks's report holds the secrets: it is kept in memory and never shown. --ignore-gitleaks-allow keeps an
// inline "gitleaks:allow" in a note from hiding a finding. Exit 0 is clean, 2 a finding, anything else a failed run.
func (g Gitleaks) Scan(ctx context.Context, text string) (string, int, error) {
	program := g.Program
	if program == "" {
		program = "gitleaks"
	}
	ctx, cancel := context.WithTimeout(ctx, scanLimit)
	defer cancel()
	cmd := command.Context(ctx, program, "stdin", "--no-banner", "--ignore-gitleaks-allow", "--report-format", "json", "--report-path", "-", "--exit-code", "2")
	cmd.Stdin = strings.NewReader(text)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return text, 0, nil
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist):
		return "", 0, Refused{"gitleaks is not installed, so the entry was not scanned and not written"}
	case !errors.As(err, &exit):
		return "", 0, Refused{"gitleaks could not be run, so the entry was not written"}
	case exit.ExitCode() != 2:
		return "", 0, Refused{"gitleaks failed, so the entry was not scanned and not written"}
	}
	var findings []struct{ Secret string }
	if json.Unmarshal(out.Bytes(), &findings) != nil || len(findings) == 0 {
		return "", 0, Refused{"gitleaks found something but its report could not be read, so the entry was not written"}
	}
	var secrets []string
	for _, f := range findings {
		// A finding that names nothing to remove, or something not in the text, is a scan whose result cannot be applied.
		if f.Secret == "" || !strings.Contains(text, f.Secret) {
			return "", 0, Refused{"gitleaks found something that could not be redacted, so the entry was not written"}
		}
		secrets = append(secrets, f.Secret)
	}
	found := len(secrets)
	// Longest first: a secret inside another is gone with it.
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, s := range secrets {
		text = strings.ReplaceAll(text, s, Redacted)
	}
	return text, found, nil
}

// Scanner is what a writer scans a note with.
type Scanner interface {
	Scan(ctx context.Context, text string) (clean string, found int, err error)
}
