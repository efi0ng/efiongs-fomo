package harness_test

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
	"github.com/efi0ng/efiongs-fomo/internal/review/harness"
)

// recorded is a real `opencode run --format json` stream (v2.4.5, a ChatGPT login, `gpt-6.2-sol`): two steps, the
// first ending in a tool call, both with cost 0. Identifiers are scrubbed.
func recorded(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/opencode-2.4.5-two-steps.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// noRoute is the real error line of a model OpenCode could not route (exit 1).
const noRoute = `{"type":"error","timestamp":0,"sessionID":"ses_test","error":{"type":"provider.no-route","message":"Model unavailable: openai/no-such-model-9"}}`

func stepFinish(cost float64, tokens string) string {
	return fmt.Sprintf(`{"type":"step_finish","part":{"type":"step-finish","reason":"stop","cost":%g,"tokens":%s}}`, cost, tokens)
}

const goodTokens = `{"input":1000,"output":10,"reasoning":0,"cache":{"read":0,"write":0}}`

// Claim 1: the recorded steps are read as steps; the tool's output and the other lines are not; the tokens are by kind.
func TestTheOpenCodeReaderReadsStepsOfARecordedStream(t *testing.T) {
	r, _ := harness.For(harness.OpenCode)
	var steps []harness.Usage
	for _, l := range recorded(t) {
		if u, s := r.Step(l); s == harness.StepRead {
			steps = append(steps, u)
		} else if s == harness.StepUnreadable {
			t.Fatalf("a recorded line is unreadable: %.80s", l)
		}
	}
	if len(steps) != 2 || steps[0].Tokens[prices.KindInput] != 5255 || steps[0].Tokens[prices.KindOutput] != 18 ||
		steps[1].Tokens[prices.KindInput] != 33 || steps[1].Tokens[prices.KindCacheRead] != 5252 || steps[1].Cost != 0 {
		t.Fatalf("steps %+v", steps)
	}
}

// Claim 4 and 5: the plan's limit is an `error` event of that type only; a retry line, a tool's output holding the text
// and a different error are not it; a failure names the error event's own message.
func TestTheOpenCodeLimitIsAnErrorEventAndAFailureNamesItsMessage(t *testing.T) {
	r, _ := harness.For(harness.OpenCode)
	limit := `{"type":"error","error":{"type":"provider.chatgpt-limit","message":"usage limit"}}`
	retry := `{"type":"retry","error":{"type":"provider.chatgpt-limit","message":"usage limit"}}`
	echoed := `{"type":"tool_use","part":{"state":{"output":"provider.chatgpt-limit"}}}`
	for name, c := range map[string]struct {
		out   string
		limit bool
	}{"the limit": {limit, true}, "a retry": {retry, false}, "text in a tool's output": {echoed, false}, "another error": {noRoute, false},
		"the limit after a good stream": {strings.Join(recorded(t), "\n") + "\n" + limit, true}} {
		if got := r.Limit(c.out); got != c.limit {
			t.Errorf("%s: limit %v, want %v", name, got, c.limit)
		}
	}
	if got := r.Failure(noRoute + "\n"); got != "Model unavailable: openai/no-such-model-9" {
		t.Errorf("failure line %q", got)
	}
	if got := r.Failure("Error: opencode: command not found"); got != "Error: opencode: command not found" {
		t.Errorf("a failure with no event falls back to the plain line, got %q", got)
	}
}

func meterOf(capUSD float64, model string) *harness.Meter {
	r, _ := harness.For(harness.OpenCode)
	list, _ := prices.Load("")
	return &harness.Meter{Cap: capUSD, Reader: r, Model: model, Prices: list}
}

// Claim 1: a step is OpenCode's own cost when it gives one, else its tokens at the list's rates, by hand; a cache write the
// list does not price counts at the input price; the cap stops a pass either way.
func TestAStepIsPricedFromTheListWhenOpenCodeGivesNoCostAndTheCapStopsEither(t *testing.T) {
	// 5255 input at 2, 18 output at 10; then 33 input at 2, 5252 cache read at 0.1, 5 output at 10 (USD per million)
	want := (5255*2 + 18*10 + 33*2 + 5252*0.1 + 5*10) / 1e6
	m := meterOf(1, "gpt-6.2-sol")
	for _, l := range recorded(t) {
		if m.Line("writer", l) {
			t.Fatalf("a pass well under the cap was stopped at %.60s", l)
		}
	}
	if got := m.State().Spent; math.Abs(got-want) > 1e-12 || m.State().NoCap != "" {
		t.Fatalf("spent %v (no cap: %q), want %v", got, m.State().NoCap, want)
	}
	write := `{"input":10,"output":0,"reasoning":0,"cache":{"read":0,"write":1000000}}` // 1000010 at the input price: 2.00002
	if m := meterOf(100, "gpt-6.2-sol"); m.Line("writer", stepFinish(0, write)) || math.Abs(m.State().Spent-2.00002) > 1e-9 {
		t.Fatalf("a cache write was not counted at the input price: %v", m.State().Spent)
	}
	for name, c := range map[string]struct {
		cost   float64
		tokens string
	}{"a cost of 0": {0, `{"input":1000000,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}`}, "a cost given": {2.5, goodTokens}} {
		m := meterOf(1.5, "gpt-6.2-sol") // 1M input is $2 by the list
		if !m.Line("writer", stepFinish(c.cost, c.tokens)) || m.State().Cut != "writer" {
			t.Errorf("%s: the pass was not stopped at the cap: %+v", name, m.State())
		}
	}
}

// Claim 2 and the done-when: a pass whose spend cannot be counted ends with the reason and not as $0: an unreadable step
// among good ones, a model with no price, a pass that ends well with no step. The check is of each pass; PI is never judged.
func TestAPassWhoseSpendCannotBeCountedIsStoppedWithAReason(t *testing.T) {
	good := stepFinish(0, goodTokens)
	for name, c := range map[string]struct {
		model, cause string
		lines        []string
		end          bool // the pass ended with exit 0 after the lines
	}{
		"an unreadable step among good ones":                             {"gpt-6.2-sol", "a step's tokens could not be read", []string{good, stepFinish(0, `{"input":1,"output":2}`), good}, false},
		"a damaged step line":                                            {"gpt-6.2-sol", "a step's tokens could not be read", []string{good, `{"type":"step_finish","part":{"cost":0,"tok`, good}, false},
		"a step line that does not decode, with a space after the colon": {"gpt-6.2-sol", "a step's tokens could not be read", []string{good, `{"type": "step_finish","part":{"cost":"free"}}`, good}, false},
		"a model with no price":                                          {"gpt-9-unlisted", "the model has no price", []string{good}, false},
		"no step at exit 0":                                              {"gpt-6.2-sol", "no step was read", []string{`{"type":"step_start"}`}, true},
	} {
		m := meterOf(100, c.model)
		stopped := false
		for _, l := range c.lines {
			stopped = m.Line("writer", l) || stopped
		}
		if c.end {
			m.EndPass("writer", 0, false)
		} else if !stopped {
			t.Errorf("%s: the pass was not stopped", name)
		}
		st := m.State()
		if st.NoCap != "the model spend cap could not be applied ("+c.cause+")" || st.NoCapPass != "writer" {
			t.Errorf("%s: reason %q in %q", name, st.NoCap, st.NoCapPass)
		}
	}
	// a step with no price still counts its tokens in the totals
	m0 := meterOf(100, "gpt-9-unlisted")
	m0.Line("writer", good)
	if st := m0.State(); st.Input != 1000 || st.Output != 10 || !st.Seen {
		t.Errorf("an unpriced step left out of the totals: %+v", st)
	}
	// the writer read steps, the triage read none: the triage is judged on its own
	m := meterOf(100, "gpt-6.2-sol")
	m.Line("writer", good)
	m.EndPass("writer", 0, false)
	m.EndPass("triage", 0, false)
	if st := m.State(); st.NoCapPass != "triage" {
		t.Errorf("a triage with no step after a writer with some: %+v", st)
	}
	// not judged: the plan's limit, a failed exit, and PI
	m = meterOf(100, "gpt-6.2-sol")
	m.EndPass("writer", 0, true)
	m.EndPass("writer", 1, false)
	pi := &harness.Meter{Cap: 1}
	pi.EndPass("writer", 0, false)
	if m.State().NoCap != "" || pi.State().NoCap != "" {
		t.Errorf("a pass was judged that is not: %+v %+v", m.State(), pi.State())
	}
}

// The final message of the recorded stream is the text of its last step; commentary, a cut step and a stream with no
// text have none.
func TestTheFinalMessageIsTheTextOfTheLastFinishedStep(t *testing.T) {
	if got, ok := harness.OpenCodeFinal(strings.Join(recorded(t), "\n")); !ok || got != "hi" {
		t.Errorf("recorded: %q, %v", got, ok)
	}
	cut := `{"type":"step_start"}` + "\n" + `{"type":"text","part":{"text":"half"}}`
	onTool := `{"type":"step_start"}` + "\n" + `{"type":"text","part":{"text":"next I check"}}` + "\n" + `{"type":"step_finish","part":{"reason":"tool-calls"}}`
	failed := onTool + "\n" + `{"type":"error","error":{"type":"provider.error","message":"request failed"}}`
	for name, out := range map[string]string{"cut": cut, "no text": `{"type":"step_start"}` + "\n" + stepFinish(0, goodTokens), "empty": "",
		"ended on a tool call": onTool, "ended on an error": failed} {
		if got, ok := harness.OpenCodeFinal(out); ok {
			t.Errorf("%s: %q", name, got)
		}
	}
}
