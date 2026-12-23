package run_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

const noRouteLine = `{"type":"error","timestamp":0,"sessionID":"ses_test","error":{"type":"provider.no-route","message":"Model unavailable: openai/no-such-model-9"}}` + "\n"

// ocStep is an OpenCode `step_finish` line with cost cost and input fresh input tokens (5 output).
func ocStep(cost float64, input int) string {
	return fmt.Sprintf(`{"type":"step_finish","part":{"type":"step-finish","reason":"stop","cost":%g,"tokens":{"input":%d,"output":5,"reasoning":0,"cache":{"read":0,"write":0}}}}`+"\n", cost, input)
}

var opencodeMarker = prmarker.Marker{Name: "example-catching", Logins: []string{"session-app[bot]"}}

// opencodeRig is a rig that runs in OpenCode at a listed model.
func opencodeRig(t *testing.T) *rig {
	r := newRig(t)
	r.job.Config.Harness, r.job.Config.Model = "opencode", "gpt-6.2-sol"
	return r
}

// stoppedPass is a pass that prints lines and then waits to be stopped by the tool, as a pass over the cap does.
func stoppedPass(r *rig, lines ...string) func(context.Context, io.Writer) (int, error) {
	return func(_ context.Context, out io.Writer) (int, error) {
		for _, l := range lines {
			_, _ = io.WriteString(out, l)
		}
		<-r.pod.killed
		return 143, nil
	}
}

// Claim 1: the cap stops an OpenCode pass whether OpenCode gives a cost or gives 0 (then the list prices the tokens:
// 1.5M fresh input tokens, over 272,000, at the long $4 a million is $6, over the $2 cap).
func TestTheCapStopsAnOpenCodePassWithOrWithoutACost(t *testing.T) {
	for name, c := range map[string]struct {
		line  string
		spent float64
	}{"a cost of 0": {ocStep(0, 1500000), 6}, "a cost given": {ocStep(3, 10), 3}} {
		t.Run(name, func(t *testing.T) {
			r := opencodeRig(t)
			r.pod.on["writer"] = stoppedPass(r, c.line)
			_, res := r.run()
			if res.ModelSpend.Cut != "writer" || math.Abs(res.ModelSpend.Spent-c.spent) > 0.001 || r.pod.count("kill") != 1 {
				t.Fatalf("spend %+v, kills %d: %s", res.ModelSpend, r.pod.count("kill"), r.output())
			}
		})
	}
}

// Claim 1 and the done-when (decisions 2 and 5): spend that only the database holds (a subagent's) stops a pass at the
// cap, the printed steps still hold the cap after the live reader has said its one line, and the passes add up: a triage
// pass is stopped by the sum of its own reading and the writer's.
func TestSpendOnlyInTheDatabaseOrAfterADeadReaderOrInAnEarlierPassStopsAtTheCap(t *testing.T) {
	for name, c := range map[string]struct {
		lines []string
		cut   string
	}{
		"a reading with no printed step":                            {[]string{reading(3)}, "writer"},
		"a reader that died after one line, then the printed steps": {[]string{reading(1), ocStep(1.2, 10), ocStep(1.2, 10)}, "writer"},
	} {
		t.Run(name, func(t *testing.T) {
			r := usageRig(t)
			r.pod.on["writer"] = stoppedPass(r, c.lines...)
			code, res := r.run()
			if code != run.ExitRan || res.ModelSpend.Cut != c.cut || res.ModelSpend.Spent < 2.3 || r.pod.count("kill") != 1 {
				t.Fatalf("exit %d, spend %+v, kills %d: %s", code, res.ModelSpend, r.pod.count("kill"), r.output())
			}
		})
	}
	t.Run("the writer's reading and the triage's add up", func(t *testing.T) {
		r := usageRig(t)
		r.pod.on["writer"] = exits(0, reading(1.5)+ocStep(0, 100))
		r.pod.on["tests"] = exits(1, "=== short test summary info ===\nFAILED t::bug - assert\n=== 1 failed, 1 passed in 1.00s ===\n")
		r.pod.on["triage"] = stoppedPass(r, reading(1))
		r.pod.on["lastread"] = exits(0, reading(1.5))
		_, res := r.run()
		if res.ModelSpend.Cut != "triage" || res.ModelSpend.Spent < 2.9 || r.pod.count("kill") != 1 {
			t.Fatalf("spend %+v, kills %d: %s", res.ModelSpend, r.pod.count("kill"), r.output())
		}
	})
}

// Claims 2 and 3 (decision 6): a pass whose spend cannot be read, priced or counted in full is never stopped for it: the
// run goes on to its end, and the result, the pull request's comment and the lease say the same state, in the same words.
func TestASpendThatCannotBeReadInFullLetsTheRunGoOnAndTheResultTheCommentAndTheLeaseSayIt(t *testing.T) {
	const part = "The model's spend is not known in full: only the main session was counted"
	const noLast = "The model's spend is not known in full: the last reading is missing"
	const nothing = "The model's spend is not known: only the time limits applied"
	noDB := exits(1, "no OpenCode database\n")
	for _, c := range []struct {
		name, model, known, words string
		writer, last              func(context.Context, io.Writer) (int, error)
	}{
		{"whole", "gpt-6.2-sol", "", "", exits(0, reading(0.5)+ocStep(0, 100)), exits(0, reading(0.6))},
		{"steps only", "gpt-6.2-sol", "part", part, exits(0, ocStep(0, 100)), noDB},
		{"an unreadable step among the steps", "gpt-6.2-sol", "part", part, exits(0, ocStep(0, 100)+`{"type":"step_finish","part":{"cost":0}}`+"\n"), noDB},
		{"no last reading", "gpt-6.2-sol", "no_last", noLast, exits(0, reading(0.5)+ocStep(0, 100)), noDB},
		{"no step", "gpt-6.2-sol", "unknown", nothing, exits(0, `{"type":"step_start"}`+"\n"), noDB},
		{"no price", "gpt-9-unlisted", "unknown", nothing, exits(0, ocStep(0, 100)), noDB},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := usageRig(t)
			r.job.Config.Model = c.model
			r.pod.on["writer"], r.pod.on["lastread"] = c.writer, c.last
			r.pod.on["tests"] = exits(1, "=== short test summary info ===\nFAILED t::bug - assert\n=== 1 failed, 1 passed in 1.00s ===\n")
			r.pod.on["triage"] = c.writer // the triage pass reads like the writer
			code, res := r.run()
			if code != run.ExitRan || !res.Ran || r.pod.count("tests") == 0 || r.pod.count("triage") == 0 || res.ModelSpend.Known != c.known || res.ModelSpend.Cut != "" {
				t.Fatalf("exit %d, ran %v, spend %+v: %s", code, res.Ran, res.ModelSpend, r.output())
			}
			comment, ran := opencodeMarker.Comment(res), r.pool.released.Ran
			if c.words == "" {
				if strings.Contains(comment, "not known") || ran.SpendNotKnown || strings.Contains(strings.Join(ran.Issues, "|"), "not known") {
					t.Errorf("a whole spend was said to be not known: %s %+v", comment, ran)
				}
				return
			}
			if !strings.Contains(comment, "\n- "+c.words+"\n") || !ran.SpendNotKnown || !slices.Contains(ran.Issues, c.words) || strings.Contains(comment, "was stopped") {
				t.Errorf("the comment %s and the lease %+v do not say %q", comment, ran, c.words)
			}
		})
	}
}

// Claim 4 and 5: the plan's limit ends an OpenCode run on the subscription from an error event only, never from a tool's
// output holding the type; a failed start names OpenCode's own message.
func TestAnOpenCodeLimitEndsTheRunAndAFailedStartNamesItsMessage(t *testing.T) {
	limit := `{"type":"error","error":{"type":"provider.chatgpt-limit","message":"usage limit"}}` + "\n"
	echoed := `{"type":"tool_use","part":{"state":{"output":"provider.chatgpt-limit"}}}` + "\n" + ocStep(0, 100)
	l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true})
	l.job.Config.Harness, l.job.Config.Model, l.job.ModelKey = "opencode", "gpt-6.2-sol", paidSentinel
	l.pod.on["writer"] = exits(1, limit)
	if code, _ := l.run(); code != run.ExitNotRun || !strings.Contains(l.result().NotRun, "limit was reached at the writer pass") {
		t.Fatalf("exit %d, not run %q", code, l.result().NotRun)
	}
	m := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true})
	m.job.Config.Harness, m.job.Config.Model, m.job.ModelKey = "opencode", "gpt-6.2-sol", paidSentinel
	m.pod.on["writer"] = exits(0, echoed)
	if code, said := m.run(); code != run.ExitRan || strings.Contains(m.result().NotRun, "limit") {
		t.Fatalf("a tool's output was taken for the limit: exit %d, %q: %s", code, m.result().NotRun, said)
	}
	r := opencodeRig(t)
	r.pod.on["writer"] = exits(1, noRouteLine)
	r.pod.on["tests"] = exits(0, noTests)
	if _, res := r.run(); res.NotRun != "the harness failed (exit 1): Model unavailable: openai/no-such-model-9" {
		t.Fatalf("not run %q", res.NotRun)
	}
}

// Claim 6 and the done-when: the harness name is the same in the result, the lease's record and the marker; a file with
// no harness key is PI in all three; an unknown harness is refused before a pod is asked for.
func TestTheHarnessNameIsTheSameInTheResultTheLeaseAndTheMarker(t *testing.T) {
	for _, c := range []struct{ key, want string }{{"", "pi"}, {"pi", "pi"}, {"opencode", "opencode"}} {
		r := newRig(t)
		r.job.Config.Harness = c.key
		r.pod.on["writer"] = writes(message(0.25, 10))
		_, res := r.run()
		if got := r.pool.released.Ran; res.Harness != c.want || got == nil || got.Harness != c.want || !strings.Contains(opencodeMarker.Comment(res), `"harness":"`+c.want+`"`) {
			t.Errorf("key %q: result %q, lease %+v, marker %s", c.key, res.Harness, got, opencodeMarker.Comment(res))
		}
	}
	r := newRig(t)
	r.job.Config.Harness = "claude"
	if code, said := r.run0(); code != run.ExitRefused || len(r.pool.requests) != 0 || !strings.Contains(said, "pi or opencode") {
		t.Errorf("an unknown harness: exit %d, %d requests: %s", code, len(r.pool.requests), said)
	}
}

// Claim: a lost connection during a pass leaves the lost connection as the reason, not "no step was read" (c6).
func TestALostConnectionDuringAnOpenCodePassIsNotNamedAsNoStep(t *testing.T) {
	r := opencodeRig(t)
	r.pod.on["writer"] = func(context.Context, io.Writer) (int, error) { return 0, errors.New("connection reset") }
	_, res := r.run()
	if res.NotRun != "the pod could not be used (connection reset)" {
		t.Fatalf("not run %q", res.NotRun)
	}
}

// Claim: the pod's keys folder is removed after the last pass, also when the cap stopped a pass (c8).
func TestTheKeysFolderIsRemovedAfterTheLastPassAlsoWhenTheCapStoppedIt(t *testing.T) {
	r := opencodeRig(t)
	r.pod.on["writer"] = stoppedPass(r, ocStep(3, 10))
	r.run()
	r.pod.mu.Lock()
	defer r.pod.mu.Unlock()
	rm, last := -1, -1
	for i, c := range r.pod.cmds {
		switch {
		case strings.Contains(c, "set -o pipefail; rm -rf ") && strings.HasSuffix(c, "/keys'\\'''"):
			rm = i
		case kindOf(c) == "writer" || kindOf(c) == "triage":
			last = i
		}
	}
	if rm < 0 || rm < last {
		t.Fatalf("the keys were removed at command %d, the last pass ran at %d", rm, last)
	}
}
