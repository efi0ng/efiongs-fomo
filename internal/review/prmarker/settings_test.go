package prmarker

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

const settingsFile = "[github]\nmarker = \"m-review\"\nlogins = [\"@DEV@\", \"svc[bot]\"]\n"

func TestAnsweringIsReadFromTheSettingsWithMarksFilled(t *testing.T) {
	a, err := ReadAnswering(settingsFile, map[string]string{"DEV": "sess[bot]"}, "svc[bot]", "")
	if err != nil || a.Name != "m-review" || a.Service != "svc[bot]" || len(a.Sessions) != 1 || a.Sessions[0] != "sess[bot]" {
		t.Fatalf("read %+v, %v", a, err)
	}
	if _, err := ReadAnswering(settingsFile, nil, "other[bot]", ""); err == nil || !strings.Contains(err.Error(), "other[bot]") {
		t.Errorf("an App not in the logins answers: %v", err)
	}
	a, err = ReadAnswering("[github]\nmarker = \"m-review\"\n", nil, "svc[bot]", "dev_bot = \"sess[bot]\"\nlanding_bot = \"svc[bot]\"\n")
	if err != nil || len(a.Sessions) != 1 || a.Sessions[0] != "sess[bot]" {
		t.Errorf("logins from the default branch's factory.toml: %+v, %v", a, err)
	}
	if _, err := ReadAnswering("[github]\nmarker = \"\"\n", nil, "svc[bot]", ""); err == nil {
		t.Error("settings with no marker were read")
	}
}

// Decision 17: a run that did not run gives the Python's words: a fixed opening of the tool's reason, never the text after it.
func TestTheHeadlineOfARunThatDidNotRunGivesAFixedOpeningOrPointsToTheRecord(t *testing.T) {
	for reason, want := range map[string]string{
		"the harness failed (exit 3): the plan says SECRET":      "the harness failed (exit 3)",
		"the harness stopped (exit 9)":                           "the harness stopped (exit 9)",
		"the model spend cap ($0.50) was reached":                "the model spend cap ($0.50)",
		"the pod spend cap ($1) was reached":                     "the pod spend cap ($1)",
		"the lease's pod cost reached the $1.00 cap":             "the reason is in the record",
		"/home/box/x: no such file; the harness failed (exit 1)": "the reason is in the record",
		"": "the reason is in the record",
	} {
		comment := Marker{Name: "m"}.Comment(result.Result{RunID: "r", Head: strings.Repeat("a", 40), NotRun: reason})
		first, _, _ := strings.Cut(comment, "\n")
		if first != "**Review: not run: "+want+"**" {
			t.Errorf("reason %q: headline %q", reason, first)
		}
	}
}

func TestStartedNotesCountsTheServicesNotesForTheHead(t *testing.T) {
	a := Answering{Name: "m", Service: "svc[bot]", Sessions: []string{"sess[bot]"}}
	head, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	comments := []githubapp.Comment{
		{Login: "svc[bot]", Body: a.Marker().StartedText(head)}, {Login: "svc[bot]", Body: a.Marker().StartedText(head)},
		{Login: "svc[bot]", Body: a.Marker().StartedText(other)}, {Login: "sess[bot]", Body: a.Marker().StartedText(head)},
	}
	if got := a.StartedNotes(comments, head); got != 2 {
		t.Errorf("counted %d", got)
	}
}
