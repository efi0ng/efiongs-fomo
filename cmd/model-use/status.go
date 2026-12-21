package main

import (
	"github.com/efi0ng/efiongs-fomo/internal/prices"

	"os"
	"strings"
	"time"
)

// reading is what one harness's files say: the turn ("" when not known), why it stopped, and its priced messages.
// readable is false when the harness ran and its cost cannot be known.
type reading struct {
	harness  string
	mtime    float64
	turn     string
	stopped  string
	usages   []prices.Message
	readable bool
}

// options are what the caller knows about the machine; a field left empty means "not known", as a missing file does.
type options struct {
	home        string
	harnessFile string // names the harness of the session in use (one line)
	paidEnvFile string // an env file; paidKey is a name in it
	paidKey     string
	process     string // the process whose running means `tests`
	prices      prices.List
	now         time.Time
}

type statusModel struct {
	Usd       *pyFloat                 `json:"usd"`
	Unpriced  []string                 `json:"unpriced"`
	Providers *byProvider              `json:"providers,omitempty"`
	Days      *orderedMap[*byProvider] `json:"days,omitempty"`
	Harness   string                   `json:"harness,omitempty"`
}

type statusLine struct {
	Turn    *string     `json:"turn"`
	Tests   bool        `json:"tests"`
	Stopped *string     `json:"stopped"`
	Plan    bool        `json:"plan"`
	Model   statusModel `json:"model"`
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// sessionHarness is the harness the harness file names, or "" (no file given or readable, or a name not known).
func sessionHarness(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	switch name := strings.TrimSpace(string(data)); name {
	case "claude", "pi", "opencode":
		return name
	}
	return ""
}

// paidRoute is true when the env file names the paid key: the name only, the value is never kept.
func paidRoute(path, key string) bool {
	if path == "" || key == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, _, found := strings.Cut(line, "=")
		if found && strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "export")) == key {
			return true
		}
	}
	return false
}

// readHarnesses is each harness that has files under home; one this tool cannot read is not readable, never a failure.
func readHarnesses(home string) []*reading {
	readers := []struct {
		name string
		read func(string) (*reading, error)
	}{{"claude", claudeStatus}, {"pi", piStatus}, {"opencode", opencodeStatus}}
	var found []*reading
	for _, reader := range readers {
		result, err := reader.read(home)
		if err != nil {
			result = &reading{} // a file this tool cannot read is null, never a failure
		}
		if result != nil {
			result.harness = reader.name
			found = append(found, result)
		}
	}
	return found
}

// status is the line of the harness in use. The named harness's reading is the current one for turn and `stopped`,
// even with no files yet (null, never another harness's); with none named, the one whose files changed last. The
// model use is every harness's, by planUse; a harness that has run a session and cannot be read leaves the cost unknown.
func status(o options) statusLine {
	named := sessionHarness(o.harnessFile)
	found := readHarnesses(o.home)
	var current *reading
	if named != "" {
		current = &reading{harness: named}
		for _, result := range found {
			if result.harness == named {
				current = result
			}
		}
	} else {
		for _, result := range found {
			if current == nil || result.mtime > current.mtime {
				current = result
			}
		}
	}
	paid := paidRoute(o.paidEnvFile, o.paidKey)
	unreadable := len(found) == 0
	var usages []prices.Message
	for _, result := range found {
		unreadable = unreadable || !result.readable
		usages = append(usages, result.usages...)
	}
	model := statusModel{Unpriced: []string{}}
	if !unreadable {
		cost := modelCost(usages, o.prices, o.now, paid, false)
		usd := pyFloat(cost.Usd)
		model = statusModel{Usd: &usd, Unpriced: cost.Unpriced, Providers: cost.Providers, Days: cost.Days}
	}
	line := statusLine{Tests: processRuns(o.process), Model: model}
	if current != nil {
		line.Model.Harness = current.harness
		line.Turn, line.Stopped = orNil(current.turn), orNil(current.stopped)
		line.Plan = planUse(map[bool]string{true: "anthropic", false: "openai"}[current.harness == "claude"], paid)
	}
	return line
}
