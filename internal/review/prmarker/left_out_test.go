package prmarker

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// left_out stays in the record: it changes no count and no word of the public comment, and another shape loses nothing.
func TestLeftOutChangesNoCountOrComment(t *testing.T) {
	run := func(leftOut string) result.Result {
		r := result.Of(result.Facts{Findings: `{"evidence": [{"claim": "a", "shown": true}],
 "correctness": [{"id": "c1", "title": "t", "evidence": "e"}], "push_back": [{"point": "p", "evidence": "e"}]` + leftOut + `}`})
		r.Published = true
		return r
	}
	m := Marker{Name: "x-review"}
	without := run("")
	if without.Counts.Correctness != 1 || without.Counts.PushBack != 1 {
		t.Fatalf("counts = %+v", without.Counts)
	}
	for name, tc := range map[string]struct {
		leftOut string
		noted   bool
	}{
		"a list":         {`, "left_out": ["Finding: SECRETWORDS"]`, false},
		"a string":       {`, "left_out": "Finding: SECRETWORDS"`, true},
		"a list of maps": {`, "left_out": [{"what": "SECRETWORDS"}]`, true},
	} {
		got := run(tc.leftOut)
		if got.Counts != without.Counts || m.Comment(got) != m.Comment(without) {
			t.Errorf("%s: counts %+v, comment:\n%s", name, got.Counts, m.Comment(got))
		}
		if (got.LeftOutNote != "") != tc.noted || got.FindingsNote != "" {
			t.Errorf("%s: left_out_note %q, findings_note %q", name, got.LeftOutNote, got.FindingsNote)
		}
	}
}
