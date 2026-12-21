package words_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// The review of the branch found these (VRL-1285); each held a bug this branch fixed.


func TestRunningRemovalIsNotOfferedAgain(t *testing.T) {
	const id = "remove:runpod:abc"
	readings := []sources.Result{
		{Name: "activity", Value: sources.Activity{Found: true, Running: true, Action: id, RunningActions: []string{id}}},
		{Name: "machines_runpod", Value: sources.Machines{Machines: []sources.Machine{
			{Provider: "runpod", ID: "abc", Name: "app-landing-1", Kind: "landing", Status: sources.Stopped},
		}}},
	}
	if _, offered := words.Decide(readings, time.Now(), 30, words.Setup{}).Offers()[id]; offered {
		t.Error("a second Remove is offered while the first is running")
	}
}

func TestSpendDoesNotCombineDifferentUTCDays(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 1, 0, 0, time.UTC)
	readings := []sources.Result{
		{Name: "spend:one", Value: sources.SpendToday{Day: "2026-12-20", Spent: 5, Cap: 10}},
		{Name: "spend:two", Value: sources.SpendToday{Day: "2026-12-21", Spent: 1, Cap: 10}},
	}
	view := words.Decide(readings, now, 60, words.Setup{Projects: []string{"one", "two"}})
	if figure := view.Now.Today.Spend.Figure; strings.Contains(figure, "$6.00") {
		t.Errorf("Today includes yesterday's spend: %s", figure)
	}
}

func TestNoSpendCapDoesNotTriggerSpendWarning(t *testing.T) {
	now := time.Now().UTC()
	readings := []sources.Result{
		{Name: "spend:app", Value: sources.SpendToday{Day: now.Format("2006-01-02")}},
	}
	view := words.Decide(readings, now, 60, words.Setup{Projects: []string{"app"}})
	if _, err := json.Marshal(view); err != nil {
		t.Errorf("cannot send the model to the window with an unset cap: %v", err)
	}
	for _, w := range view.Warnings {
		if strings.Contains(w.Title, "Pod runs have cost") {
			t.Errorf("warned on an unset spend cap: %s", w.Title)
		}
	}
}

func TestOneFailedRepositoryKeepsHealthyOpenPullRequestsVisible(t *testing.T) {
	var pull sources.OpenPull
	pull.Pull = githubapp.Pull{Number: 7, HTMLURL: "https://github.com/acme/app/pull/7"}
	pull.Base.Ref = "main"
	pull.Head.Ref = "wip/plan-7"
	readings := []sources.Result{
		{Name: "pulls:app", Value: sources.PullRequests{Project: "app", Target: "main", Pulls: []sources.OpenPull{pull}}},
		{Name: "pulls:other", CantTell: true, Why: "GitHub refused the question (403)"},
	}
	view := words.Decide(readings, time.Now(), 60, words.Setup{Projects: []string{"app", "other"}})
	if len(view.Merges.Pulls.Rows) != 1 || view.Merges.Pulls.Rows[0].URL != pull.HTMLURL {
		t.Errorf("healthy repository's pull request is missing: %+v", view.Merges.Pulls)
	}
}
