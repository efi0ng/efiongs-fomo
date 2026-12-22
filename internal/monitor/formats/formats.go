// Package formats gives the tests the shared samples in testdata/: what the landing writes on a pull request, what the Droplet's daemon
// leaves in its notes, the box's memory line, and the reading of each written by hand in expected.json, so a change to a format that misses
// a reader fails a test.
package formats

import (
	"embed"
	"encoding/json"
	"testing"
	"time"
)

//go:embed testdata
var samples embed.FS

// Sample is one sample file's text.
func Sample(t testing.TB, name string) string {
	t.Helper()
	data, err := samples.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Spend is the day's spend sample's hand-written reading: cost and runs of each kind.
type Spend struct {
	Sample   string `json:"sample"`
	Day      string `json:"day"`
	Expected map[string]struct {
		Cost float64 `json:"cost"`
		Runs int     `json:"runs"`
	} `json:"expected"`
}

// CommandLog is what a command log's sample reads as, with the inputs the reader is given (is the wrapper alive, how old).
type CommandLog struct {
	Alive    bool    `json:"alive"`
	AgeS     float64 `json:"age_s"`
	Action   string  `json:"action"`
	Title    string  `json:"title"`
	Running  bool    `json:"running"`
	ExitCode *int    `json:"exit_code"`
	Pid      *int    `json:"pid"`
	LastLine string  `json:"last_line"`
}

// Expected is expected.json.
type Expected struct {
	ResultOutcome map[string][]*string  `json:"result_outcome"`
	DaySpend      Spend                 `json:"day_spend"`
	ToolsWords    map[string]string     `json:"tools_words"`
	Now           string                `json:"now"`
	StepWords     map[string]string     `json:"step_words"`
	CommandLogs   map[string]CommandLog `json:"command_logs"`
}

// Load reads expected.json.
func Load(t testing.TB) Expected {
	t.Helper()
	var e Expected
	if err := json.Unmarshal([]byte(Sample(t, "expected.json")), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// NowTime is the clock every sample's reading uses.
func (e Expected) NowTime(t testing.TB) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, e.Now)
	if err != nil {
		t.Fatal(err)
	}
	return at
}
