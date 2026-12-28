package scan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// MinGitleaks is the oldest gitleaks the hooks accept. It is apart from the pin of what the Factory installs, and is
// raised only when an older one is unsafe.
const MinGitleaks = "8.30.1"

const install = "install gitleaks " + MinGitleaks + " or newer (https://github.com/gitleaks/gitleaks/releases; on Windows `winget install Gitleaks.Gitleaks`, on a Mac `brew install gitleaks`) and put it on the path"

// leakExit is gitleaks' exit status when it finds something; 1 is its own failure.
const leakExit = 2

// finding is what a refusal says of a leak. The secret and its line are never read from the report.
type finding struct {
	RuleID, File, Commit string
}

// Gitleaks is the program on the path, when it is new enough.
func (s Scanner) Gitleaks() (string, error) {
	path, err := s.LookPath("gitleaks")
	if err != nil {
		return "", fmt.Errorf("gitleaks is not installed: %s", install)
	}
	cmd := command.New(path, "version")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gitleaks cannot run (%w): %s", err, install)
	}
	have, ok := parseVersion(string(out))
	if !ok {
		return "", fmt.Errorf("%s does not say its version: %s", path, install)
	}
	least, _ := parseVersion(MinGitleaks)
	for i := range have {
		if have[i] != least[i] {
			if have[i] < least[i] {
				return "", fmt.Errorf("%s is older than %s: %s", path, MinGitleaks, install)
			}
			break
		}
	}
	return path, nil
}

func parseVersion(text string) (v [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(text), "v"), ".")
	if len(parts) != len(v) {
		return v, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// leaks runs `gitleaks git` in the worktree over what `what` names. The repository's own gitleaks settings
// (.gitleaks.toml, .gitleaksignore, gitleaks:allow) hold, as they do for a scan of its history.
func (s Scanner) leaks(path, what string) ([]finding, error) {
	args := []string{"git", "--redact", "--no-banner", "--no-color", "--log-level", "error",
		"--exit-code", strconv.Itoa(leakExit), "--report-format", "json", "--report-path", "-", what}
	cmd := command.New(path, args...)
	cmd.Dir, cmd.Env = s.Dir, environ()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	code := 0
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return nil, fmt.Errorf("gitleaks cannot run: %w", err)
	}
	// gitleaks' own output is never passed on: it can quote what it scanned.
	again := fmt.Sprintf("see why with: gitleaks git --redact \"%s\"", what)
	if code != 0 && code != leakExit {
		return nil, fmt.Errorf("gitleaks failed (exit %d), so nothing is known to be clean; %s", code, again)
	}
	var found []finding
	// A report is an array, empty when clean: `null` decodes without error and leaves found nil.
	if json.Unmarshal(out.Bytes(), &found) != nil || found == nil || (code == leakExit && len(found) == 0) {
		return nil, fmt.Errorf("gitleaks' report cannot be read; %s", again)
	}
	// gitleaks exits 0 after a git it ran has failed, and only says so here.
	if len(found) == 0 && errs.Len() > 0 {
		return nil, fmt.Errorf("gitleaks reported an error, so nothing is known to be clean; %s", again)
	}
	return found, nil
}

// fileName is the finding's file. gitleaks keeps git's "b/" on a file a merge's resolution had a conflict in.
func (s Scanner) fileName(f finding) string {
	plain, prefixed := strings.CutPrefix(f.File, "b/")
	if !prefixed || f.Commit == "" {
		return f.File
	}
	if _, err := s.output("cat-file", "-e", f.Commit+":"+f.File); err == nil {
		return f.File
	}
	return plain
}

// secrets refuses what gitleaks finds in each of what.
func (s Scanner) secrets(advice string, what ...string) bool {
	path, err := s.Gitleaks()
	if err != nil {
		s.Say("refused: %v", err)
		return false
	}
	passed := true
	for _, w := range what {
		found, err := s.leaks(path, w)
		if err != nil {
			s.Say("refused: %v", err)
			passed = false
			continue
		}
		for _, f := range found {
			where := ""
			if f.Commit != "" {
				where = " (commit " + short(f.Commit) + ")"
			}
			s.Say("gitleaks: %s in '%s'%s", printable(f.RuleID), printable(s.fileName(f)), where)
		}
		if len(found) > 0 {
			s.Say("refused: gitleaks found a secret; %s; a false positive is the owner's to judge", advice)
			passed = false
		}
	}
	return passed
}
