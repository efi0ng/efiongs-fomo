package harness

import (
	"fmt"
	"strconv"
)

// The harnesses a review can run in.
const (
	OpenCode = "opencode"
)

// Step is what one line of a stream is to the meter.
type Step int

const (
	NotStep        Step = iota // not the end of a model step
	StepRead                   // the end of a step, with its usage
	StepUnreadable             // the end of a step whose tokens cannot be read
)

// Reader is one harness's way of telling what its stream says.
type Reader interface {
	Name() string
	// Step reads one line of the stream.
	Step(line string) (Usage, Step)
	// Limit is whether the stream ends on the ChatGPT plan's limit.
	Limit(out string) bool
	// Failure is the line that says why a command failed.
	Failure(out string) string
	// Strict is whether the harness's own cost cannot be trusted: the meter prices each step itself from the list. A
	// step that cannot be read or priced is not counted and stops nothing (the time limits hold the pass), and the
	// result's model_spend.known says how much was read.
	Strict() bool
}

// Names are the harness names a review file may give.
var Names = []string{OpenCode}

// For is the reader of a harness by name, and false for a name no reader has (an empty name included).
func For(name string) (Reader, bool) {
	if name == OpenCode {
		return openCodeReader{}, true
	}
	return nil, false
}

// Refusal is why a review file may not name this harness, or "" when it may. An empty name is refused too, with the fix.
func Refusal(name string) string {
	if _, ok := For(name); ok {
		return ""
	}
	fix := "use harness = " + strconv.Quote(OpenCode)
	if name == "" {
		return "harness is needed: " + fix
	}
	return fmt.Sprintf("harness %q is not one the review knows: %s", name, fix)
}
