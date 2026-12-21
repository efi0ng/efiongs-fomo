package run_test

import (
	"context"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// textStep is an OpenCode step that prints text and ends the message, at cost and input tokens.
func textStep(text string, cost float64, input int) string {
	return `{"type":"step_start"}` + "\n" + `{"type":"text","part":{"type":"text","text":"` + text + `"}}` + "\n" + ocStep(cost, input)
}

// secondRig is an OpenCode session with a second pass: the first prints "first answer", the prompt command a prompt.
func secondRig(t *testing.T) *rig {
	r := opencodeRig(t)
	sessionize(r)
	r.job.Config.Commands.SecondPrompt = "SECOND-PROMPT-CMD"
	r.job.Config.Limits.SecondS = 300
	r.pod.on["writer"] = writes(textStep("first answer", 0.2, 10))
	r.pod.on["second-prompt"] = writes("SECOND PROMPT\n")
	r.pod.on["second"] = writes(textStep("second answer", 0.2, 10))
	return r
}

func (r *rig) afterCommand() string { return r.pod.cmds[r.index("after")] }

// toldEnd is whether the after command is handed how the second pass ended (the value is quoted, and the command twice).
func (r *rig) toldEnd(end string) bool {
	_, rest, _ := strings.Cut(r.afterCommand(), "REVIEW_SECOND_END=")
	if len(rest) > 20 {
		rest = rest[:20]
	}
	return strings.Contains(rest, end)
}

// Claims 1 and 5: with two passes the after command is handed both final messages, each in its own file read from the
// last step of its stream (not the commentary before a tool call), both passes spend on one meter, and the prompt command
// ran after the first pass and before the second.
func TestTwoPassesHandTheAfterCommandBothFinalMessagesAndShareOneMeter(t *testing.T) {
	r := secondRig(t)
	r.pod.on["writer"] = writes(textStep("commentary", 0.1, 10), textStep("first answer", 0.2, 10))
	code, res := r.run()
	if code != run.ExitRan || !res.Ran || res.Session.SecondEnd != "ended" || res.Session.FinalNote != "" {
		t.Fatalf("exit %d, session %+v: %s", code, res.Session, r.output())
	}
	run1 := "/work/review/" + r.pool.requests[0].Run
	if r.pod.uploads[run1+"/out/session.final.md"] != "first answer\n" || r.pod.uploads[run1+"/out/second.final.md"] != "second answer\n" {
		t.Errorf("final files: %q", r.pod.uploads)
	}
	if got := r.pod.uploads[run1+"/out/second-prompt.md"]; got != "" {
		t.Errorf("the prompt is the command's own output on the pod, not an upload: %q", got)
	}
	if !(r.index("writer") < r.index("second-prompt") && r.index("second-prompt") < r.index("second") && r.index("second") < r.index("after")) {
		t.Fatalf("order: %q", r.pod.cmds)
	}
	for _, want := range []string{"REVIEW_FIRST_FINAL=", "session.final.md", "REVIEW_SECOND_FINAL=", "second.final.md"} {
		if !strings.Contains(r.afterCommand(), want) {
			t.Errorf("the after command lacks %q: %s", want, r.afterCommand())
		}
	}
	if !r.toldEnd("ended") {
		t.Errorf("the after command is not told: %s", r.afterCommand())
	}
	if math.Abs(res.ModelSpend.Spent-0.5) > 0.001 {
		t.Errorf("both passes, one meter: %+v", res.ModelSpend)
	}
}

// Claim 1 (must catch): spend of the first pass counts against the second's cap: a second pass that takes the total past
// the cap is stopped, the first pass's work stays, and the after command still runs, told "cap".
func TestACapCrossedInTheSecondPassStopsItAndTheAfterCommandStillRuns(t *testing.T) {
	r := secondRig(t)
	r.pod.on["writer"] = writes(textStep("first answer", 1.2, 10))
	r.pod.on["second"] = stoppedPass(r, textStep("part", 0.5, 10), textStep("more", 0.5, 10))
	code, res := r.run()
	if code != run.ExitRan || !res.Ran || res.ModelSpend.Cut != "second" || res.Session.SecondEnd != "cap" || r.pod.count("kill") != 1 || r.pod.count("after") != 1 {
		t.Fatalf("exit %d, ran %v, spend %+v, session %+v, kills %d, after %d", code, res.Ran, res.ModelSpend, res.Session, r.pod.count("kill"), r.pod.count("after"))
	}
	if !r.toldEnd("cap") {
		t.Errorf("the after command is not told: %s", r.afterCommand())
	}
}

// Claim 2: a second pass that failed, ran past its limit or hit the plan's limit does not lose the first: the after
// command runs and is told which.
func TestASecondPassThatFailsOrIsCutLeavesTheAfterCommandRunningAndTold(t *testing.T) {
	limit := `{"type":"error","error":{"type":"provider.chatgpt-limit","message":"usage limit"}}` + "\n"
	for _, c := range []struct{ name, end, want string }{
		{"failed", "failed", "failed"},
		{"timeout", "timeout", "timeout"},
		{"limit", "limit", "limit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := secondRig(t)
			switch c.name {
			case "failed":
				r.pod.on["second"] = exits(1, "Error: boom\n")
			case "timeout":
				r.pod.on["second"] = exits(124, "")
			case "limit":
				l := newLoginRig(t, 200, "", modellogin.Answer{Token: subA, UsePaidKey: true})
				r = l.rig
				r.job.Config.Harness, r.job.Config.Model = "opencode", "gpt-6.2-sol"
				sessionize(r)
				r.job.Config.Commands.SecondPrompt, r.job.Config.Limits.SecondS = "SECOND-PROMPT-CMD", 300
				r.pod.on["writer"] = writes(textStep("first answer", 0.2, 10))
				r.pod.on["second-prompt"] = writes("SECOND PROMPT\n")
				r.pod.on["second"] = exits(1, limit)
				code, _ := l.run()
				res := r.result()
				checkSecondEnd(t, r, code, res.Session.SecondEnd, res.Ran, c.end, c.want)
				return
			}
			code, res := r.run()
			checkSecondEnd(t, r, code, res.Session.SecondEnd, res.Ran, c.end, c.want)
		})
	}
}

func checkSecondEnd(t *testing.T, r *rig, code int, end string, ran bool, wantEnd, wantEnv string) {
	t.Helper()
	if code != run.ExitRan || !ran || end != wantEnd || r.pod.count("after") != 1 || !r.toldEnd(wantEnv) {
		t.Fatalf("exit %d, ran %v, end %q, after %d: %s", code, ran, end, r.pod.count("after"), r.output())
	}
}

// Claims 3 and 4: with no first pass that ended well (it failed, or crossed the cap) neither the prompt command, the
// second pass nor the after command runs; a prompt command that prints nothing skips the second pass only.
func TestTheSecondPassNeedsAFirstPassThatEndedWellAndAPrompt(t *testing.T) {
	r := secondRig(t)
	r.pod.on["writer"] = exits(1, "Error: no\n")
	if code, res := r.run(); code != run.ExitNotRun || res.Ran || r.pod.count("second-prompt")+r.pod.count("second")+r.pod.count("after") != 0 {
		t.Fatalf("a failed first pass went on: exit %d: %s", code, r.output())
	}
	c := secondRig(t)
	c.pod.on["writer"] = stoppedPass(c, textStep("x", 1.5, 10), textStep("y", 1.5, 10))
	if code, res := c.run(); code != run.ExitNotRun || res.Ran || c.pod.count("second-prompt")+c.pod.count("second")+c.pod.count("after") != 0 {
		t.Fatalf("a first pass over the cap went on: exit %d: %s", code, c.output())
	}
	s := secondRig(t)
	s.pod.on["second-prompt"] = func(context.Context, io.Writer) (int, error) { return 0, nil }
	code, res := s.run()
	if code != run.ExitRan || !res.Ran || res.Session.SecondEnd != "skipped" || s.pod.count("second") != 0 || s.pod.count("after") != 1 ||
		!s.toldEnd("skipped") {
		t.Fatalf("exit %d, session %+v, second %d: %s", code, res.Session, s.pod.count("second"), s.output())
	}
}

// Claim 5: a stream with no final message writes no file for it, says so in the run and the result, and the pass is not
// failed for it.
func TestAStreamWithNoFinalMessageSaysSo(t *testing.T) {
	r := secondRig(t)
	r.pod.on["writer"] = writes(ocStep(0.2, 10))
	code, res := r.run()
	run1 := "/work/review/" + r.pool.requests[0].Run
	if code != run.ExitRan || !strings.Contains(res.Session.FinalNote, "session pass's stream has no final message") || !strings.Contains(r.output(), "has no final message") {
		t.Fatalf("exit %d, session %+v: %s", code, res.Session, r.output())
	}
	if _, ok := r.pod.uploads[run1+"/out/session.final.md"]; ok || r.pod.uploads[run1+"/out/second.final.md"] != "second answer\n" {
		t.Errorf("uploads: %q", r.pod.uploads)
	}
}

// Claim 6: with the key left out the session's commands are today's: no final files, no second-pass variables.
func TestASessionWithoutASecondPromptKeepsTodaysCommands(t *testing.T) {
	r := opencodeRig(t)
	sessionize(r)
	r.pod.on["writer"] = writes(textStep("answer", 0.2, 10))
	if code, res := r.run(); code != run.ExitRan || res.Session.SecondEnd != "" || res.Session.FinalNote != "" {
		t.Fatalf("exit %d, session %+v: %s", code, res.Session, r.output())
	}
	all := strings.Join(r.pod.cmds, "\n") + strings.Join(r.pod.uploadLog, "\n")
	for _, no := range []string{"REVIEW_FIRST_FINAL", "REVIEW_SECOND", ".final.md", "second-prompt"} {
		if strings.Contains(all, no) {
			t.Errorf("%q appears with no second prompt", no)
		}
	}
}

// The owner's test (2026-12-21): the cap holds the sum of both passes as the pod's usage reader reads it (the reading
// lines and the last reading after each pass), not the printed steps. The first pass's reading is under the cap, the
// second pass's takes the sum over it: `second` is stopped, the after command still runs, told "cap", and each pass's
// reading is kept under its own name.
func TestASecondPassReadingThatTakesTheSumOverTheCapStopsItAndBothReadingsAreKept(t *testing.T) {
	r := secondRig(t)
	r.job.UsageTool = []byte("a model-use build")
	// the cap is $2: the first pass reads $1.2, the second $1.0; no step prints a cost, so only the readings can cut
	r.pod.on["writer"] = writes(textStep("first answer", 0, 10), reading(1.2))
	r.pod.on["second"] = stoppedPass(r, reading(1.0))
	lasts := []float64{1.2, 1.0}
	r.pod.on["lastread"] = func(_ context.Context, out io.Writer) (int, error) {
		usd := lasts[0]
		lasts = lasts[1:]
		_, err := io.WriteString(out, reading(usd))
		return 0, err
	}
	code, res := r.run()
	if code != run.ExitRan || !res.Ran || res.ModelSpend.Cut != "second" || !res.ModelSpend.Stopped || res.Session.SecondEnd != "cap" ||
		r.pod.count("kill") != 1 || r.pod.count("after") != 1 || !r.toldEnd("cap") {
		t.Fatalf("exit %d, ran %v, spend %+v, session %+v, kills %d, after %d: %s", code, res.Ran, res.ModelSpend, res.Session, r.pod.count("kill"), r.pod.count("after"), r.output())
	}
	first, second := res.ModelSpend.Reads["session"], res.ModelSpend.Reads["second"]
	if first.Usd == nil || *first.Usd != 1.2 || second.Usd == nil || *second.Usd != 1.0 || len(res.ModelSpend.Reads) != 2 {
		t.Errorf("each pass's reading under its own name: %+v", res.ModelSpend.Reads)
	}
	if math.Abs(res.ModelSpend.Spent-2.2) > 0.001 {
		t.Errorf("spent %v, want the sum 2.2", res.ModelSpend.Spent)
	}
}
