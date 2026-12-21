package run_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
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
// 1.5M fresh input tokens at $2 a million is $3, over the $2 cap).
func TestTheCapStopsAnOpenCodePassWithOrWithoutACost(t *testing.T) {
	for name, line := range map[string]string{"a cost of 0": ocStep(0, 1500000), "a cost given": ocStep(3, 10)} {
		t.Run(name, func(t *testing.T) {
			r := opencodeRig(t)
			r.pod.on["writer"] = stoppedPass(r, line)
			_, res := r.run()
			if res.ModelSpend.Cut != "writer" || math.Abs(res.ModelSpend.Spent-3) > 0.001 || r.pod.count("kill") != 1 || res.ModelSpend.NoCap != "" {
				t.Fatalf("spend %+v, kills %d: %s", res.ModelSpend, r.pod.count("kill"), r.output())
			}
		})
	}
}

// Claims 2 and 3: a pass whose spend cannot be counted is stopped with the reason, the review pass as the run's not-run
// reason (and the comment's headline) and the triage pass as a note, even after a review pass that had steps.
func TestAnOpenCodePassWithNoCountableSpendStopsAndTheReasonReachesTheComment(t *testing.T) {
	const prefix = "the model spend cap could not be applied"
	for _, c := range []struct {
		name, model, cause string
		pass               func(r *rig) func(context.Context, io.Writer) (int, error)
	}{
		{"no step", "gpt-6.2-sol", "no step was read", func(*rig) func(context.Context, io.Writer) (int, error) {
			return exits(0, `{"type":"step_start"}`+"\n")
		}},
		{"an unreadable step", "gpt-6.2-sol", "a step's tokens could not be read", func(r *rig) func(context.Context, io.Writer) (int, error) {
			return stoppedPass(r, ocStep(0, 100), `{"type":"step_finish","part":{"cost":0}}`+"\n")
		}},
		{"no price", "gpt-9-unlisted", "the model has no price", func(r *rig) func(context.Context, io.Writer) (int, error) {
			return stoppedPass(r, ocStep(0, 100))
		}},
	} {
		t.Run("review: "+c.name, func(t *testing.T) {
			r := opencodeRig(t)
			r.job.Config.Model = c.model
			r.pod.on["writer"] = c.pass(r)
			code, res := r.run()
			want := prefix + " (" + c.cause + "); the writer pass was stopped"
			if code != run.ExitNotRun || res.Ran || res.NotRun != want || r.pod.count("tests") != 0 {
				t.Fatalf("exit %d, ran %v, not run %q, want %q", code, res.Ran, res.NotRun, want)
			}
			if headline := strings.SplitN(opencodeMarker.Comment(res), "\n", 2)[0]; headline != "**Review: not run: "+prefix+" ("+c.cause+")**" {
				t.Errorf("the comment says %q", headline)
			}
		})
	}
	t.Run("triage after a review pass that had steps", func(t *testing.T) {
		r := opencodeRig(t)
		r.pod.on["writer"] = exits(0, ocStep(0, 100))
		r.pod.on["tests"] = exits(1, "=== short test summary info ===\nFAILED t::bug - assert\n=== 1 failed, 1 passed in 1.00s ===\n")
		r.pod.on["triage"] = exits(0, `{"type":"step_start"}`+"\n")
		code, res := r.run()
		want := prefix + " (no step was read); the triage pass was stopped"
		if code != run.ExitRan || !res.Ran || res.Triage.Note != want || res.ModelSpend.NoCapPass != "triage" {
			t.Fatalf("exit %d, ran %v, note %q, spend %+v", code, res.Ran, res.Triage.Note, res.ModelSpend)
		}
		if c := opencodeMarker.Comment(res); !strings.Contains(c, "\n- Cut short: "+prefix+" (no step was read): the triage pass was stopped") {
			t.Errorf("no note in the comment: %s", c)
		}
	})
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
	if res.NotRun != "the pod could not be used (connection reset)" || res.ModelSpend.NoCap != "" {
		t.Fatalf("not run %q, spend %+v", res.NotRun, res.ModelSpend)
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
