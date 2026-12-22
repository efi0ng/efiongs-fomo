package quality

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// CheckLists parses the project's known-flaky list, budgets file and approved-slow list as files under root, as the
// commands read them, and returns each fault, naming its file and entry. A list the settings do not name is not
// checked; a known-flaky or approved list that is absent is empty, a budgets file that is absent is a fault.
func (s *Settings) CheckLists(root string) []error {
	var faults []error
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	if text, err := os.ReadFile(at(s.KnownFlaky)); err == nil {
		if _, err := ParseKnownFlaky(string(text), s.KnownFlaky); err != nil {
			faults = append(faults, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		faults = append(faults, err)
	}
	var tiers []float64
	if s.TimeBudgets != "" {
		if b, err := LoadBudgets(at(s.TimeBudgets)); err != nil {
			faults = append(faults, err)
		} else {
			tiers = b.Tiers
		}
	}
	if s.SlowApproved != "" {
		if _, err := LoadApproved(at(s.SlowApproved), tiers); err != nil {
			faults = append(faults, err)
		}
	}
	return faults
}
