package answer

import (
	"os"
	"strings"
	"testing"
)

// The desk reads the recipe itself: a template it cannot fill answers every asked review "not run".
func TestBothPromptsBuildFromTheFactorysOwnRecipe(t *testing.T) {
	recipe, err := os.ReadFile("../../../docs/review-run.md")
	must(t, err)
	review, triage, err := buildPrompts(textPlans(`{"description":"PLANTEXT","children":{"nodes":[]}}`), plan, "wip/"+plan, string(recipe), "LOGLINE")
	must(t, err)
	for _, want := range []string{"wip/" + plan, "PLANTEXT", "(the plan has no steps)", "LOGLINE"} {
		if !strings.Contains(review, want) {
			t.Errorf("the review prompt lacks %q", want)
		}
	}
	if strings.TrimSpace(triage) == "" {
		t.Error("the triage prompt is empty")
	}
}
