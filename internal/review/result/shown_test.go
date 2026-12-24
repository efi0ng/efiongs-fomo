package result

import "testing"

// A shown claim carries no "how"; it still parses and counts as shown, a claim that is not shown counts as a gap.
func TestShownClaimWithoutHowCountsAsShown(t *testing.T) {
	r := Of(Facts{Findings: `{"evidence": [{"claim": "a", "shown": true}, {"claim": "b", "shown": false, "how": "no test"}],
 "correctness": [], "push_back": [{"point": "p", "evidence": "e"}]}`})
	if r.Counts.EvidenceShown != 1 || r.Counts.EvidenceGaps != 1 || r.Counts.PushBack != 1 {
		t.Fatalf("counts = %+v", r.Counts)
	}
}

// A failed harness run still gets its failure line, read as OpenCode prints it, also for a result that names no harness
// (an older one), where no reader is found by the empty name.
func TestAFailedHarnessRunKeepsItsFailureLineWithOrWithoutAHarnessName(t *testing.T) {
	const out = "{\"type\":\"error\",\"error\":{\"type\":\"provider.no-route\",\"message\":\"Model unavailable: x\"}}\n"
	for _, name := range []string{"opencode", ""} {
		r := Of(Facts{Harness: name, HarnessRC: 1, HarnessOut: out})
		if want := "the harness failed (exit 1): Model unavailable: x"; r.NotRun != want {
			t.Errorf("harness %q: %q, want %q", name, r.NotRun, want)
		}
	}
}
