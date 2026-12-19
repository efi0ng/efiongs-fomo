package queue

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Number formats are the Python comment's, which the monitor and old comments read: a count shows as a whole number, a
// figure with `%g` keeps six digits, and a ratio shows as the job wrote it.

func g(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }

// whole is a count as text; a figure that is not whole shows as it is.
func whole(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func plural(n float64, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

// splitLines splits as Python's str.splitlines does: at every kind of line break, dropping a final empty piece.
func splitLines(text string) []string {
	var lines []string
	start := 0
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029, '\r':
			lines = append(lines, string(runes[start:i]))
			if runes[i] == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(runes) {
		lines = append(lines, string(runes[start:]))
	}
	return lines
}

func testList(tests []string, heading string) []string {
	if len(tests) == 0 {
		return nil
	}
	lines := []string{heading}
	for _, t := range tests {
		lines = append(lines, fmt.Sprintf("  - `%s`", t))
	}
	return lines
}

// podLine is the "Pod" bullet with one nested bullet each for the CPUs usable, the workers, the load, the host CPUs
// free and the CPU test, leaving out what the run did not record; empty when it recorded nothing.
func podLine(pod *PodReading, fitness *Fitness) string {
	if pod == nil {
		pod = &PodReading{}
	}
	if fitness == nil {
		fitness = &Fitness{}
	}
	var parts []string
	if pod.Usable != nil {
		if pod.CPUs != nil {
			parts = append(parts, fmt.Sprintf("%s of %s CPUs usable", whole(*pod.Usable), whole(*pod.CPUs)))
		} else {
			parts = append(parts, whole(*pod.Usable)+" CPUs usable")
		}
	}
	if pod.Workers != nil {
		parts = append(parts, whole(*pod.Workers)+" "+plural(*pod.Workers, "worker"))
	}
	switch {
	case pod.LoadStart != nil:
		load := "load " + g(*pod.LoadStart) + " at start"
		if pod.LoadEnd != nil {
			load += ", " + g(*pod.LoadEnd) + " at end"
		}
		parts = append(parts, load)
	case pod.LoadEnd != nil:
		parts = append(parts, "load "+g(*pod.LoadEnd)+" at end")
	}
	if fitness.Free != nil {
		parts = append(parts, g(*fitness.Free)+" host CPUs free")
	}
	if fitness.Slowdown != nil {
		parts = append(parts, "CPU test "+g(*fitness.Slowdown)+"x")
	}
	if len(parts) == 0 {
		return ""
	}
	lines := []string{"- Pod:"}
	for _, p := range parts {
		lines = append(lines, "  - "+p)
	}
	return strings.Join(lines, "\n")
}

// measures are the figures of the "Measures" bullet; a figure not known is nil.
type measures struct {
	NetTests         *float64    `json:"net_tests"`
	TestsPerCodeLine json.Number `json:"tests_per_code_line"`
	BringUp          *float64    `json:"bring_up_s"`
	Suite            *float64    `json:"suite_s"`
	FixtureShare     *float64    `json:"fixture_share"`
}

// measuresLine is the "Measures" bullet of a landing, one nested bullet each: what the branch changed in tests and
// code, then the pod's start-up, the suite and the set-up share. A figure not known is said so, never shown as 0.
func measuresLine(raw json.RawMessage) string {
	var m measures
	_ = json.Unmarshal(raw, &m) // null or unreadable: nothing is known
	var parts []string
	if m.NetTests == nil {
		parts = append(parts, "tests not counted (the branch's commits were not found)")
	} else {
		net := int(*m.NetTests)
		switch {
		case net == 0:
			parts = append(parts, "no net change in tests")
		case net == 1 || net == -1:
			parts = append(parts, fmt.Sprintf("%+d test", net))
		default:
			parts = append(parts, fmt.Sprintf("%+d tests", net))
		}
		if m.TestsPerCodeLine != "" {
			parts = append(parts, string(m.TestsPerCodeLine)+" test lines per code line")
		} else {
			parts = append(parts, "no code lines changed")
		}
	}
	var known []string
	if m.BringUp != nil {
		known = append(known, fmt.Sprintf("pod start-up %.0f s", *m.BringUp))
	}
	if m.Suite != nil {
		known = append(known, fmt.Sprintf("suite %.0f s", *m.Suite))
	}
	if m.FixtureShare != nil {
		known = append(known, fmt.Sprintf("set-up %.0f%% of test time", *m.FixtureShare*100))
	}
	parts = append(parts, known...)
	if len(known) < 3 {
		if len(known) > 0 {
			parts = append(parts, "some pod times not known (no timing log or the pod did not run)")
		} else {
			parts = append(parts, "pod times not known (no timing log or the pod did not run)")
		}
	}
	lines := []string{"- Measures:"}
	for _, p := range parts {
		lines = append(lines, "  - "+p)
	}
	return strings.Join(lines, "\n")
}
