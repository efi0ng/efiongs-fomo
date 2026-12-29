package mapcaretaker

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// Pending asks map-check whether the card's invariant list is waiting to be judged.
func Pending(root, mapCheck, cardPath string) (bool, error) {
	var out, errs bytes.Buffer
	cmd := command.New(mapCheck, "invariants", "pending", "--root", root, cardPath)
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("%s invariants pending failed: %s", mapCheck, tail(errs.String()+out.String(), 300))
	}
	switch strings.TrimSpace(out.String()) {
	case "pending":
		return true, nil
	case "not pending":
		return false, nil
	}
	return false, fmt.Errorf("%s invariants pending answered %q", mapCheck, tail(out.String(), 100))
}

// Invariants is what map-check made of the invariant pass's decisions.
type Invariants struct {
	// Judged is true when every line was decided and every decision held: only then is the list marked judged.
	Judged bool
	// Entries are what map-check said about each line it removed or rewrote, and each rule that stays; the count line is left out.
	Entries []string
	// Removed and Rewritten count the lines the edit removed or rewrote; Stayed the rules whose decision failed its check.
	Removed, Rewritten, Stayed int
	// Note is why nothing was applied: the pass did not run, or map-check could not use its decisions.
	Note string
}

// ApplyInvariants applies the decisions in the file at decisions to the card: a line whose decision holds is changed, one
// whose decision fails stays as it is. A decision file map-check refuses as a whole changes nothing.
func ApplyInvariants(root string, s Settings, mapCheck, card, decisions string) (Invariants, error) {
	var out, errs bytes.Buffer
	principles, err := principlesPath(root, s, filepath.Dir(decisions))
	if err != nil {
		return Invariants{}, err
	}
	cmd := command.New(mapCheck, "invariants", "apply", "--root", root, "--card", filepath.Join(root, s.CardPath(card)),
		"--decisions", decisions, "--principles", principles)
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return Invariants{}, fmt.Errorf("%s could not run: %w", mapCheck, err)
	}
	found := parseInvariants(out.String())
	switch {
	case err == nil:
		found.Judged = true
	case exit.ExitCode() != 1:
		return Invariants{Note: "map-check could not use the decisions: " + tail(out.String()+errs.String(), 300)}, nil
	}
	return found, nil
}

var countLine = regexp.MustCompile(`^\d+ problem\(s\)$`)

// parseInvariants reads map-check's lines: each starts with `invariants: `; a line that goes on is indented.
func parseInvariants(text string) Invariants {
	var found Invariants
	for _, line := range strings.Split(text, "\n") {
		switch entry, ok := strings.CutPrefix(line, "invariants: "); {
		case ok && countLine.MatchString(entry):
		case ok:
			found.Entries = append(found.Entries, entry)
		case strings.HasPrefix(line, " ") && len(found.Entries) > 0:
			found.Entries[len(found.Entries)-1] += "\n" + line
		}
	}
	for _, entry := range found.Entries {
		switch first, _, _ := strings.Cut(entry, "\n"); {
		case strings.HasPrefix(first, "rule "):
			found.Stayed++
		case strings.HasSuffix(first, " removed"):
			found.Removed++
		case strings.Contains(first, " rewritten, now: "):
			found.Rewritten++
		}
	}
	return found
}
