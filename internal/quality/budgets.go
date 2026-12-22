package quality

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Budgets are the call-time budgets of a project's budgets file: its tiers and one budget per marker name, plus
// `ordinary` for a test with none. Setup is never budgeted.
type Budgets struct {
	Tiers   []float64
	Names   []string // the budgets' names in the file's order
	Seconds map[string]float64
}

// ForMarkers is the budget of a test with these markers: the largest of its markers' budgets, else ordinary.
func (b *Budgets) ForMarkers(markers []string) float64 {
	limit := b.Seconds["ordinary"]
	found := false
	for _, m := range markers {
		if v, ok := b.Seconds[m]; ok && m != "ordinary" && (!found || v > limit) {
			limit, found = v, true
		}
	}
	return limit
}

// Line is the budgets in the times report: `ordinary 3, media 8`.
func (b *Budgets) Line() string {
	parts := make([]string, len(b.Names))
	for i, n := range b.Names {
		parts[i] = fmt.Sprintf("%s %g", n, b.Seconds[n])
	}
	return strings.Join(parts, ", ")
}

func tierList(tiers []float64) string {
	parts := make([]string, len(tiers))
	for i, t := range tiers {
		parts[i] = fmt.Sprintf("%g", t)
	}
	return strings.Join(parts, ", ")
}

// LoadBudgets reads a budgets file. A budget or tier list that is missing, a missing ordinary budget, or a budget that
// is not a tier is refused, naming the file.
func LoadBudgets(path string) (*Budgets, error) {
	name := filepath.ToSlash(path)
	var doc struct {
		Tiers   []float64          `toml:"tiers"`
		Budgets map[string]float64 `toml:"budgets"`
	}
	md, err := toml.DecodeFile(path, &doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(doc.Tiers) == 0 {
		return nil, fmt.Errorf("%s: tiers is missing", name)
	}
	if _, ok := doc.Budgets["ordinary"]; !ok {
		return nil, fmt.Errorf("%s: [budgets] needs ordinary", name)
	}
	b := &Budgets{Tiers: doc.Tiers, Seconds: doc.Budgets}
	for _, k := range md.Keys() {
		if len(k) == 2 && k[0] == "budgets" {
			b.Names = append(b.Names, k[1])
		}
	}
	for _, budget := range b.Names {
		if !slices.Contains(b.Tiers, b.Seconds[budget]) {
			return nil, fmt.Errorf("%s: budget %s = %g is not a tier (%s)", name, budget, b.Seconds[budget], tierList(b.Tiers))
		}
	}
	return b, nil
}

// Approved is one entry of the approved-slow list: a test the owner let run longer than its budget.
type Approved struct {
	Test       string  `toml:"test"`
	Seconds    float64 `toml:"seconds"`
	Reason     string  `toml:"reason"`
	ApprovedBy string  `toml:"approved_by"`
	Date       string  `toml:"date"`
	FollowUp   string  `toml:"follow_up"`
}

// LoadApproved reads the approved-slow list; a file that is absent is an empty list. An entry missing a field, not
// signed approved_by = "owner", or whose seconds are not one of tiers (when tiers is given) is refused by name.
func LoadApproved(path string, tiers []float64) ([]Approved, error) {
	name := filepath.ToSlash(path)
	var doc struct {
		Approved []Approved `toml:"approved"`
	}
	if _, err := toml.DecodeFile(path, &doc); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	for _, e := range doc.Approved {
		var missing []string
		if e.Test == "" {
			missing = append(missing, "test")
		}
		if e.Seconds == 0 {
			missing = append(missing, "seconds")
		}
		for _, f := range [][2]string{{"reason", e.Reason}, {"approved_by", e.ApprovedBy}, {"date", e.Date}, {"follow_up", e.FollowUp}} {
			if f[1] == "" {
				missing = append(missing, f[0])
			}
		}
		switch {
		case len(missing) > 0:
			return nil, fmt.Errorf("%s: entry %q needs %s", name, e.Test, strings.Join(missing, ", "))
		case e.ApprovedBy != "owner":
			return nil, fmt.Errorf("%s: entry %q needs approved_by = \"owner\"", name, e.Test)
		case tiers != nil && !slices.Contains(tiers, e.Seconds):
			return nil, fmt.Errorf("%s: entry %q has seconds = %g, not a tier (%s)", name, e.Test, e.Seconds, tierList(tiers))
		}
	}
	return doc.Approved, nil
}

// Limits are what each test is held to: its approved time, else its markers' budget.
type Limits struct {
	Budgets  *Budgets
	Approved []Approved
	byTest   map[string]float64
}

// LoadLimits reads the budgets file and the approved list the settings name, under root.
func (s *Settings) LoadLimits(root string) (*Limits, error) {
	if s.TimeBudgets == "" {
		return nil, errors.New("[quality] time_budgets is missing")
	}
	b, err := LoadBudgets(filepath.Join(root, filepath.FromSlash(s.TimeBudgets)))
	if err != nil {
		return nil, err
	}
	l := &Limits{Budgets: b}
	if s.SlowApproved != "" {
		if l.Approved, err = LoadApproved(filepath.Join(root, filepath.FromSlash(s.SlowApproved)), b.Tiers); err != nil {
			return nil, err
		}
	}
	l.byTest = map[string]float64{}
	for _, e := range l.Approved {
		l.byTest[e.Test] = e.Seconds
	}
	return l, nil
}

// For is a test's limit in seconds.
func (l *Limits) For(id string, markers []string) float64 {
	if v, ok := l.byTest[id]; ok {
		return v
	}
	return l.Budgets.ForMarkers(markers)
}

// ReadTiming reads and parses a timing log file.
func ReadTiming(path string) (*TimingLog, error) {
	text, err := readText(path)
	if err != nil {
		return nil, err
	}
	log, err := ParseTiming(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.ToSlash(path), err)
	}
	return log, nil
}
