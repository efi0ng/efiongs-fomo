package results

import (
	"encoding/json"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
)

// sampleBots are the names the shared samples are written with.
var sampleBots = Bots{Landing: "acme-landing[bot]", Session: "acme-session[bot]", Result: "acme-result", Soak: "acme-soak", Review: "acme-review"}

func post(login, body string) Comment {
	c := Comment{CreatedAt: "2026-12-12T10:00:00Z", Body: body, IssueURL: "x/issues/5"}
	c.User.Login = login
	return c
}

func TestTheSamplesReadAsTheHandWrittenResultOutcomesAndSpendByKind(t *testing.T) {
	expected := formats.Load(t)
	for name, want := range expected.ResultOutcome {
		outcome, cause := ResultOutcome(formats.Sample(t, name))
		wantOutcome, wantCause := "", ""
		if want[0] != nil {
			wantOutcome = *want[0]
		}
		if want[1] != nil {
			wantCause = *want[1]
		}
		if outcome != wantOutcome || cause != wantCause {
			t.Errorf("%s reads (%q, %q), want (%q, %q)", name, outcome, cause, wantOutcome, wantCause)
		}
	}
	var comments []Comment
	if err := json.Unmarshal([]byte(formats.Sample(t, expected.DaySpend.Sample)), &comments); err != nil {
		t.Fatal(err)
	}
	spend, err := DaySpend(expected.DaySpend.Day, comments, nil, sampleBots)
	if err != nil {
		t.Fatal(err)
	}
	if len(spend) != len(expected.DaySpend.Expected) {
		t.Fatalf("kinds %+v, want %+v", spend, expected.DaySpend.Expected)
	}
	for _, kind := range spend {
		want := expected.DaySpend.Expected[kind.Kind]
		if kind.Cost != want.Cost || kind.Runs != want.Runs {
			t.Errorf("%s: %+v, want %+v", kind.Kind, kind, want)
		}
	}
	reviews := ReviewRuns(comments, sampleBots)
	if len(reviews) != 1 || reviews[0].PR != 218 || reviews[0].CostUSD == nil || *reviews[0].CostUSD != 0.5 || reviews[0].ModelUSD == nil || *reviews[0].ModelUSD != 0.6 ||
		reviews[0].Harness != "pi" || reviews[0].Model != "gpt-5.2" || reviews[0].At != "2026-12-04T09:40:00Z" {
		t.Errorf("the review run the shared sample holds, with its model's cost, harness and model: %+v", reviews)
	}
	withScheduled, _ := DaySpend(expected.DaySpend.Day, comments, []Record{{StartedUTC: "2026-12-04T03:00:00Z", CostUSD: 1.5, Scheduled: true}, {RunID: "20261203-020000-x", CostUSD: 9}}, sampleBots)
	if last := withScheduled[len(withScheduled)-1]; last.Kind != "scheduled" || last.Runs != 1 || last.Cost != 1.5 || Total(withScheduled) != 2.51 {
		t.Errorf("the scheduled full runs add to the total only: %+v", withScheduled)
	}
}

func TestOnlyTheNamedBotsCommentsCountSoAReplacedAppIsFollowedAndTheOldNamesAreNot(t *testing.T) {
	bots := Bots{Landing: "new-one[bot]", Session: "new-dev[bot]", Result: "acme-result", Review: "acme-review"}
	review := `<!-- acme-review: {"run_id":"r1","cost_usd":0.5} -->`
	landing := `<!-- acme-result: {"run_id":"l1","cost_usd":2} -->`
	comments := []Comment{post("new-dev[bot]", review), post("old-dev[bot]", review), post("old-one[bot]", landing), post("new-one[bot]", landing), post("a-person", landing)}

	spend, err := DaySpend("2026-12-12", comments, nil, bots)
	if err != nil {
		t.Fatal(err)
	}
	if got := Total(spend); got != 2.5 {
		t.Errorf("the day's spend counts the new session bot's review and the new landing bot's run only: %+v", spend)
	}
	if runs := ReviewRuns(comments, bots); len(runs) != 1 {
		t.Errorf("review runs by the new bots: %+v", runs)
	}
	if results, err := LandingResults(comments, bots); err != nil || len(results) != 1 {
		t.Errorf("landing results only from the new landing bot: %+v, %v", results, err)
	}
}

func TestTheDaysSpendCountsOnlyTheProjectsOwnMarkersAndLoginsAndAProjectWithoutAMarkerHasNoSuchRuns(t *testing.T) {
	apps := Bots{Landing: "one[bot]", Session: "eva[bot]", Result: "acme-result", Soak: "acme-soak", Review: "acme-review"}
	review := func(login, marker, cost string) Comment {
		return post(login, `Review.<!-- `+marker+`: {"head":"h","run_id":"r","ran":true,"cost_usd":`+cost+`,"model_usd":0,"route":"subscription"} -->`)
	}
	comments := []Comment{review("eva[bot]", "acme-review", "0.5"), review("one[bot]", "acme-review", "0.25"), review("eva[bot]", "other-review", "9"),
		review("stranger[bot]", "acme-review", "9"), review("one[bot]", "acme-review-2", "9")}
	spend, err := DaySpend("2026-12-12", comments, nil, apps)
	if err != nil {
		t.Fatal(err)
	}
	if tests := spend[1]; tests.Kind != "tests" || tests.Cost != 0.75 || tests.Runs != 2 {
		t.Errorf("0.5 and 0.25 under its own marker, from its own bots: %+v", spend)
	}
	bare, err := DaySpend("2026-12-12", comments, nil, Bots{Landing: "one[bot]", Session: "eva[bot]"})
	if err != nil || Total(bare) != 0 || bare[0].Runs+bare[1].Runs+bare[2].Runs != 0 {
		t.Errorf("a project with no markers has no runs of any kind: %+v, %v", bare, err)
	}
}
