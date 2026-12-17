package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
)

// Claim 4: `drop --json` says the pod, whether it was dropped, why it was refused and the lines, for each reason a drop
// is refused, for a drop that failed otherwise and for one that worked.
func TestDropJSONGivesEachRefusalReasonAndTheOutcome(t *testing.T) {
	for _, c := range []struct {
		err  error
		msg  string
		want string
	}{
		{devpod.Refused{Reason: "x", Kind: devpod.RefusedUnpushed, Lines: []string{"a: 1 commit", "b: dirty"}}, "", `{"name":"p1","dropped":false,"refused":"unpushed","lines":["a: 1 commit","b: dirty"]}`},
		{devpod.Refused{Reason: "x", Kind: devpod.RefusedLookFailed, Lines: []string{"the look failed"}}, "", `{"name":"p1","dropped":false,"refused":"look_failed","lines":["the look failed"]}`},
		{devpod.Refused{Reason: "x", Kind: devpod.RefusedNoAnswer, Lines: []string{"no answer"}}, "", `{"name":"p1","dropped":false,"refused":"no_answer","lines":["no answer"]}`},
		{errors.New("the pool refused"), "", `{"name":"p1","dropped":false,"refused":null,"lines":["the pool refused"]}`},
		{nil, "dropped p1", `{"name":"p1","dropped":true,"refused":null,"lines":["dropped p1","a note"]}`},
	} {
		var out bytes.Buffer
		if err := writeDrop(&out, "p1", c.msg, c.err, []string{"a note"}); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(out.String()); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
}
