package harness

import "github.com/efi0ng/efiongs-fomo/internal/modellogin"

// The harnesses a review can run in.
const (
	PI       = "pi"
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
	// Strict is whether the harness's own cost cannot be trusted: the meter prices each step itself and a pass whose
	// spend cannot be counted is stopped.
	Strict() bool
}

// Names are the harness names a review file may give.
var Names = []string{PI, OpenCode}

// For is the reader of a harness by name, and false for a name no reader has. An empty name is PI.
func For(name string) (Reader, bool) {
	switch name {
	case "", PI:
		return piReader{}, true
	case OpenCode:
		return openCodeReader{}, true
	}
	return nil, false
}

type piReader struct{}

func (piReader) Name() string { return PI }
func (piReader) Step(line string) (Usage, Step) {
	if u, ok := UsageOf(line); ok {
		return u, StepRead
	}
	return Usage{}, NotStep
}
func (piReader) Limit(out string) bool     { return ErrorCodeIn(out, modellogin.LimitCode) }
func (piReader) Failure(out string) string { return FailureLine(out) }
func (piReader) Strict() bool              { return false }
