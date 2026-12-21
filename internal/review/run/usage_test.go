package run_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// reading is a line of `model-use pass` for a pass that spent usd.
func reading(usd float64) string {
	return passreading.Reading{V: 1, Kind: passreading.Kind, Usd: &usd, Input: 1000, Output: 10, Unpriced: []string{}}.Line() + "\n"
}

// usageRig is an OpenCode rig that has a model-use for the pod.
func usageRig(t *testing.T) *rig {
	r := opencodeRig(t)
	r.job.UsageTool = []byte("a model-use build")
	return r
}

// indexOf is the place of the first command of the kind (or -1).
func (f *fakePod) indexOf(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.cmds {
		if kindOf(c) == kind {
			return i
		}
	}
	return -1
}

// Claims 3 and 4 and the done-when: the lines the pass's reader prints and the last reading, made after the pass ended
// and before its folder went, reach the review after a normal end, a cap stop and a time limit; when the last reading is
// not made the live one stays, marked not final, and with no reading at all the pass has none, never a $0.
func TestTheLiveLinesAndTheLastReadingReachTheReviewAndTheFolderGoesAfterIt(t *testing.T) {
	live := "\n" + reading(1.5)
	for _, c := range []struct {
		name  string
		pass  func(r *rig) func(context.Context, io.Writer) (int, error)
		last  func(context.Context, io.Writer) (int, error)
		want  float64 // the reading's dollars, 0 for none
		final bool
	}{
		{"a normal end", func(*rig) func(context.Context, io.Writer) (int, error) { return exits(0, live+ocStep(0, 100)) }, exits(0, reading(2.5)), 2.5, true},
		{"a stop at the cap", func(r *rig) func(context.Context, io.Writer) (int, error) { return stoppedPass(r, live, ocStep(3, 10)) }, exits(0, reading(2.5)), 2.5, true},
		{"the time limit", func(*rig) func(context.Context, io.Writer) (int, error) { return exits(124, live) }, exits(0, reading(2.5)), 2.5, true},
		{"a last reading that fails", func(*rig) func(context.Context, io.Writer) (int, error) { return exits(0, live+ocStep(0, 100)) }, exits(1, "no OpenCode database\n"), 1.5, false},
		{"no reading at all", func(*rig) func(context.Context, io.Writer) (int, error) { return exits(0, ocStep(0, 100)) }, exits(1, "no OpenCode database\n"), 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := usageRig(t)
			r.pod.on["writer"], r.pod.on["lastread"] = c.pass(r), c.last
			_, res := r.run()
			got, has := res.ModelSpend.Reads["writer"]
			if want := c.want != 0; has != want || has && (got.Usd == nil || *got.Usd != c.want || got.Final != c.final) {
				t.Errorf("reading %+v (has %v), want %v final %v: %s", got, has, c.want, c.final, r.output())
			}
			writer, last := r.pod.indexOf("writer"), r.pod.indexOf("lastread")
			folder := "/keys/pass-writer"
			if writer < 0 || last < writer || !strings.Contains(r.pod.cmds[writer], "REVIEW_PASS_DIR=") || !strings.Contains(r.pod.cmds[writer], folder) ||
				!strings.Contains(r.pod.cmds[last], folder) || !strings.Contains(r.pod.cmds[last], "rm -rf") {
				t.Errorf("the pass ran at %d and the last reading at %d: %v", writer, last, r.pod.cmds)
			}
			if strings.Contains(res.HarnessVersion+res.NotRun, `"kind":"pass"`) {
				t.Errorf("a reading line reached the result: %q", res.NotRun)
			}
		})
	}
}

// Claim 5: a review with no model-use to place, or a pod that is not linux-amd64, runs to its end with no reading, and
// the pass's folder still goes.
func TestAReviewWithNoModelUseToPlaceStillRunsAndTheFolderStillGoes(t *testing.T) {
	for name, set := range map[string]func(r *rig){
		"no model-use given":    func(r *rig) { r.job.UsageTool = nil },
		"a pod of another kind": func(r *rig) { r.pod.on["machine"] = exits(1, "") },
	} {
		t.Run(name, func(t *testing.T) {
			r := usageRig(t)
			set(r)
			r.pod.on["writer"] = exits(0, ocStep(0, 100))
			code, res := r.run()
			if code != run.ExitRan || !res.Ran || len(res.ModelSpend.Reads) != 0 || r.pod.indexOf("lastread") < 0 || strings.Contains(strings.Join(r.pod.cmds, "\n"), "pass --data") {
				t.Errorf("exit %d, ran %v, reads %v: %s", code, res.Ran, res.ModelSpend.Reads, r.output())
			}
			for path := range r.pod.uploads {
				if strings.HasSuffix(path, "/bin/model-use") {
					t.Errorf("model-use was uploaded to %s", path)
				}
			}
		})
	}
}

// fakeModelUse stands in for model-use on a real shell: `pass --data DIR [--watch]` prints the spend kept in DIR/opencode.db
// (a number) as the reading of the pass, and fails with no database, as the real one does. Watching it never ends by itself.
const fakeModelUse = `#!/bin/sh
dir="$3"
line() { printf '{"v":1,"kind":"pass","usd":%s,"input":1000,"output":10,"cache_read":0,"cache_written":0,"unpriced":[]}\n' "$(cat "$dir/opencode.db")"; }
[ -f "$dir/opencode.db" ] || [ "$4" = --watch ] || { echo "no OpenCode database in $dir" >&2; exit 1; }
if [ "$4" = --watch ]; then while :; do [ -f "$dir/opencode.db" ] && line; sleep 0.1; done; fi
line
`

// Claim 3 and the done-when, in a real shell: the pass ends when OpenCode ends though its reader would run for ever; the
// last reading is made after it, the folder is gone before the tests run, and a project whose run ignores the folder gets
// no reading, never $0.
func TestARealShellPassEndsWithOpenCodeNotWithItsReaderAndTheFolderGoes(t *testing.T) {
	step := `echo '{"type":"step_finish","part":{"cost":0.01,"tokens":{"input":10,"output":5,"reasoning":0,"cache":{"read":0,"write":0}}}}'`
	for name, c := range map[string]struct {
		run  string
		want float64
	}{
		"a run that keeps its data in the folder": {`mkdir -p "$REVIEW_PASS_DIR/data/opencode" && echo 2.5 > "$REVIEW_PASS_DIR/data/opencode/opencode.db"; sleep 1; ` + step, 2.5},
		"a run that ignores the folder":           {step, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r, deps := realRig(t)
			cfg := &r.job.Config
			cfg.Harness, cfg.Model = "opencode", "gpt-6.2-sol"
			cfg.Commands.Report = "echo harness-1.2.3"
			cfg.Commands.Run = c.run
			// the first command after the pass: is the folder gone by then
			cfg.Commands.Test = `{ [ -e "$REVIEW_ROOT/keys/pass-writer" ] && echo there || echo gone; } > "$REVIEW_OUT/folder"; echo '=== 1 passed in 1.00s ==='`
			r.job.UsageTool = []byte(fakeModelUse)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			start := time.Now()
			code := run.Run(ctx, deps, r.job)
			res := r.result()
			if code != run.ExitRan || !res.Ran || time.Since(start) > 20*time.Second {
				t.Fatalf("exit %d after %v, ran %v, not run %q\n%s", code, time.Since(start), res.Ran, res.NotRun, r.output())
			}
			got, has := res.ModelSpend.Reads["writer"]
			if want := c.want != 0; has != want || has && (got.Usd == nil || *got.Usd != c.want || !got.Final) {
				t.Errorf("reading %+v (has %v), want %v final", got, has, c.want)
			}
			if state := string(r.pub.files[0]["folder"]); strings.TrimSpace(state) != "gone" {
				t.Errorf("the pass's folder was %q when the tests ran", state)
			}
		})
	}
}
