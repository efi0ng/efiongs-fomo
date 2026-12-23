package harness_test

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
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

// Claim 1: a step is OpenCode's own cost when it gives one, else its tokens at the list's rates, by hand (a cache write at
// the shorter cache-write rate); the cap stops a pass either way.
func TestAStepIsPricedFromTheListWhenOpenCodeGivesNoCostAndTheCapStopsEither(t *testing.T) {
	// 5255 input at 2, 18 output at 10; then 33 input at 2, 5252 cache read at 0.1, 5 output at 10 (USD per million)
	want := (5255*2 + 18*10 + 33*2 + 5252*0.1 + 5*10) / 1e6
	m := meterOf(1, "gpt-6.2-sol")
	for _, l := range recorded(t) {
		if m.Line("writer", l) {
			t.Fatalf("a pass well under the cap was stopped at %.60s", l)
		}
	}
	if got := m.State().Spent; math.Abs(got-want) > 1e-12 {
		t.Fatalf("spent %v, want %v", got, want)
	}
	write := `{"input":10,"output":0,"reasoning":0,"cache":{"read":0,"write":100000}}` // 10 input at 2, 100k cache writes at 2.5: 0.25002
	if m := meterOf(100, "gpt-6.2-sol"); m.Line("writer", stepFinish(0, write)) || math.Abs(m.State().Spent-0.25002) > 1e-9 {
		t.Fatalf("a cache write was not counted at the list's cache-write price: %v", m.State().Spent)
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

// Claims 1 and 2 (decisions 2, 5, 6): a pass's spend is the larger of its latest whole reading and its printed steps, a
// reading replaces only its own pass's earlier one and passes add up, the cap stops on the sum, and a spend that cannot be
// read stops nothing and is named by its state.
func TestAReadingReplacesItsOwnPassesSpendPassesAddUpAndAnUnreadableSpendStopsNothing(t *testing.T) {
	usd := func(v float64) passreading.Reading {
		return passreading.Reading{V: 1, Kind: passreading.Kind, Usd: &v, Unpriced: []string{}}
	}
	good := stepFinish(0.5, goodTokens)
	m := meterOf(2, "gpt-6.2-sol")
	m.Begin("writer")
	// subagent spend that only the database holds
	if m.Note("writer", usd(1.5), false) {
		t.Fatal("stopped under the cap")
	}
	// a later reading of the same pass replaces the earlier one, even a lower one: it is the whole spend then
	m.Note("writer", usd(1.0), false)
	if got := m.State().Spent; math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("a reading did not replace the pass's earlier one: %v", got)
	}
	m.Begin("triage")
	if m.Note("triage", usd(0.9), false) || math.Abs(m.State().Spent-1.9) > 1e-9 {
		t.Fatalf("passes did not add up: %+v", m.State())
	}
	// a reading of the writer after the triage began replaces the writer's own spend only, and the sum is over the cap
	if !m.Note("writer", usd(1.2), false) || m.State().Cut != "writer" || math.Abs(m.State().Spent-2.1) > 1e-9 {
		t.Fatalf("the sum was not stopped at: %+v", m.State())
	}
	if m.Start("triage2") {
		t.Error("a pass started over the cap")
	}

	// a reader that died after its first line: the printed steps go on counting from the larger of the two
	m = meterOf(2, "gpt-6.2-sol")
	m.Begin("writer")
	m.Note("writer", usd(1.0), false)
	stopped := false
	for i := 0; i < 5 && !stopped; i++ {
		stopped = m.Line("writer", good)
	}
	if !stopped || m.State().Cut != "writer" {
		t.Errorf("the printed steps did not hold the cap after the reader died: %+v", m.State())
	}

	// no stop for an unreadable or unpriced spend, in any of its forms; each state in its words
	good0 := stepFinish(0, goodTokens)
	for name, c := range map[string]struct {
		model, known string
		lines        []string
		read         *passreading.Reading
		final        bool
	}{
		"a whole last reading":             {"gpt-6.2-sol", "", []string{good}, ptr(usd(0.5)), true},
		"a live reading and no last one":   {"gpt-6.2-sol", harness.KnownNoLast, []string{good}, ptr(usd(0.5)), false},
		"steps only, one damaged":          {"gpt-6.2-sol", harness.KnownPart, []string{good, `{"type":"step_finish","part":{"cost":0,"tok`, `{"type": "step_finish","part":{"cost":"free"}}`}, nil, false},
		"a reading with an unpriced model": {"gpt-6.2-sol", harness.KnownPart, []string{good}, &passreading.Reading{V: 1, Kind: passreading.Kind, Unpriced: []string{"x"}}, true},
		"no price, no reading":             {"gpt-9-unlisted", harness.KnownNothing, []string{good0}, nil, false},
		"no step and no reading":           {"gpt-6.2-sol", harness.KnownNothing, []string{`{"type":"step_start"}`}, nil, false},
	} {
		m := meterOf(100, c.model)
		m.Begin("writer")
		for _, l := range c.lines {
			if m.Line("writer", l) {
				t.Errorf("%s: a pass was stopped by a spend it could not read", name)
			}
		}
		if c.read != nil {
			m.Note("writer", *c.read, c.final)
		}
		if st := m.State(); st.Known != c.known || st.Cut != "" {
			t.Errorf("%s: known %q, cut %q, want %q", name, st.Known, st.Cut, c.known)
		}
	}
	for known, words := range map[string]string{
		harness.KnownPart:    "The model's spend is not known in full: only the main session was counted",
		harness.KnownNoLast:  "The model's spend is not known in full: the last reading is missing",
		harness.KnownNothing: "The model's spend is not known: only the time limits applied",
		"":                   "",
	} {
		if got := (harness.State{Known: known}).KnownWords(); got != words {
			t.Errorf("%q says %q", known, got)
		}
	}
	// a step with no price still counts its tokens; a final reading never stops a pass that has ended; a second pass of
	// one name keeps the first's spend; PI is never judged
	m0 := meterOf(100, "gpt-9-unlisted")
	m0.Line("writer", good0)
	if st := m0.State(); st.Input != 1000 || st.Output != 10 || !st.Seen {
		t.Errorf("an unpriced step left out of the totals: %+v", st)
	}
	m = meterOf(3, "gpt-6.2-sol")
	m.Begin("session")
	m.Note("session", usd(1.5), true)
	m.Begin("session")
	if m.Note("session", usd(1.0), false) || math.Abs(m.State().Spent-2.5) > 1e-9 || len(m.State().Reads) != 2 {
		t.Errorf("a second pass of the same name replaced the first's spend: %+v", m.State())
	}
	pi := &harness.Meter{Cap: 1}
	pi.Begin("writer")
	if st := pi.State(); st.Known != "" {
		t.Errorf("PI judged: %+v", st)
	}
}

func ptr[T any](v T) *T { return &v }

// A pass's tokens in the state follow its spend: the whole reading when it holds more than the printed steps (the
// subagents), else the printed steps; the result's spend and tokens are then of one scope.
func TestTheStatesTokensAreTheWholeReadingsWhenItHoldsMoreThanThePrintedSteps(t *testing.T) {
	usd := 1.0
	read := func(in, cacheRead, out int64) passreading.Reading {
		return passreading.Reading{V: 1, Kind: passreading.Kind, Usd: &usd, Input: in, CacheRead: cacheRead, Output: out, Unpriced: []string{}}
	}
	m := meterOf(5, "gpt-6.2-sol")
	m.Begin("writer")
	m.Line("writer", stepFinish(0.5, goodTokens)) // 1000 in, 10 out printed
	m.Note("writer", read(5000, 2000, 300), true)
	if s := m.State(); s.Input != 7000 || s.Output != 300 {
		t.Fatalf("tokens %d in, %d out; want the reading's 7000 and 300", s.Input, s.Output)
	}
	m = meterOf(5, "gpt-6.2-sol")
	m.Begin("writer")
	m.Line("writer", stepFinish(0.5, goodTokens))
	m.Note("writer", read(100, 0, 1), true)
	if s := m.State(); s.Input != 1000 || s.Output != 10 {
		t.Fatalf("tokens %d in, %d out; a smaller reading must keep the printed 1000 and 10", s.Input, s.Output)
	}
}

// Claim 14 (cap): a later reading that cannot be priced (a model with no price) does not erase the spend an earlier reading
// of the pass measured: the cap still counts it, across passes.
func TestAnUnpricedReadingKeepsTheLastPricedSpendOfItsPassForTheCap(t *testing.T) {
	m := meterOf(1, "gpt-6.2-sol")
	m.Begin("writer")
	m.Note("writer", passreading.Reading{V: 1, Kind: passreading.Kind, Usd: ptr(0.75)}, false)
	m.Note("writer", passreading.Reading{V: 1, Kind: passreading.Kind, Unpriced: []string{"unlisted"}}, true)
	if !m.Start("triage") {
		t.Fatal("$0.75 is under the $1 cap")
	}
	m.Begin("triage")
	if !m.Line("triage", stepFinish(0.3, goodTokens)) || m.State().Cut != "triage" {
		t.Errorf("$0.75 measured plus $0.30 must stop triage: %+v", m.State())
	}
	if !m.State().Stopped {
		t.Errorf("triage was running, so it was stopped: %+v", m.State())
	}
}

// Claim 14: a pass the cap kept from starting was not stopped, and the words say so.
func TestAPassTheCapKeptFromStartingIsNotSaidToHaveBeenStopped(t *testing.T) {
	m := meterOf(1, "gpt-6.2-sol")
	m.Begin("writer")
	m.Note("writer", passreading.Reading{V: 1, Kind: passreading.Kind, Usd: ptr(1.1)}, true)
	if m.Start("triage") {
		t.Fatal("triage started over the cap")
	}
	if got := m.State().CutWords(); got != "Cut short at the model spend cap ($1.00): the triage pass did not run" {
		t.Errorf("words: %q", got)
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
	length := `{"type":"step_start"}` + "\n" + `{"type":"text","part":{"text":"unfinished"}}` + "\n" + `{"type":"step_finish","part":{"reason":"length"}}`
	failed := onTool + "\n" + `{"type":"error","error":{"type":"provider.error","message":"request failed"}}`
	for name, out := range map[string]string{"cut": cut, "no text": `{"type":"step_start"}` + "\n" + stepFinish(0, goodTokens), "empty": "",
		"ended on a tool call": onTool, "cut at the length limit": length, "ended on an error": failed} {
		if got, ok := harness.OpenCodeFinal(out); ok {
			t.Errorf("%s: %q", name, got)
		}
	}
}
