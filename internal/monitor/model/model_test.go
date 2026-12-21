package model

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

var setup = words.Setup{Projects: []string{"app"}}

func TestThePageCarriesTheStartErrorTheTitleTheGreyedGPUPriorityAndTheVersion(t *testing.T) {
	m := Build("the window could not start", words.View{}, "", "v0.1.0", DefaultSwitches(), false)
	if m.Error != "the window could not start" || m.Title != "Factory Monitor" || m.Version != "monitor v0.1.0" {
		t.Errorf("the page is %q %q %q", m.Error, m.Title, m.Version)
	}
	if got := Build("", words.View{}, "", "v0.1.0", DefaultSwitches(), false).Error; got != "" {
		t.Errorf("a good start carries the error %q", got)
	}
	p := m.Settings.Providers
	if p.Enabled || p.Hover != "not connected yet" || strings.Join(p.Order, ",") != "RunPod,Vast.ai" {
		t.Errorf("GPU provider priority is %+v", p)
	}
	text, _ := json.Marshal(m)
	for _, gone := range []string{"Cloud processing", "compression", "storage"} {
		if strings.Contains(string(text), gone) {
			t.Errorf("the page still holds %q", gone)
		}
	}
}

func TestTabCountsShowOnlyWhatWaitsForTheOwnerAndHistoryHasNone(t *testing.T) {
	two := 2
	var view words.View
	view.Merges.Pulls.Count = &two
	var ids []string
	counts := map[string]int{}
	for _, tab := range Build("", view, "", "", DefaultSwitches(), false).Tabs {
		counts[tab.ID], ids = tab.Count, append(ids, tab.ID)
	}
	if counts["merges"] != 2 || counts["history"] != 0 || counts["now"] != 0 || strings.Join(ids, " ") != "now merges history" {
		t.Errorf("tabs %v counts %v", ids, counts)
	}
	for _, tab := range Build("", words.View{}, "", "", DefaultSwitches(), false).Tabs {
		if tab.Count != 0 {
			t.Errorf("an unread %s tab shows %d", tab.ID, tab.Count)
		}
	}
}

func readings(at time.Time) []sources.Result {
	sweep := func(name, id string) sources.SweepRecord {
		return sources.SweepRecord{Sweep: name, RunID: id, Started: at.Add(-time.Hour).Format(time.RFC3339), Result: "ok"}
	}
	return []sources.Result{
		{Name: "merged:app", Value: sources.MergedPullRequests{Project: "app", PRs: []sources.MergedPullRequest{{Number: 1, Plan: "a", MergedAt: at.Add(-2 * time.Hour)}, {Number: 2, Plan: "b", MergedAt: at.Add(-3 * time.Hour)}}}},
		{Name: "sweeps:app", Value: sources.Sweeps{Project: "app", Records: []sources.SweepRecord{sweep("downloads", "1"), sweep("full-suite", "2"), sweep("downloads", "3")}}},
	}
}

func TestHistoryOpensOnAllAChoiceChangesThePageAndIsKeptNowhere(t *testing.T) {
	chosen := func(m Page) string {
		for _, c := range m.History.Choices {
			if c.Chosen {
				return c.ID
			}
		}
		return ""
	}
	a := New(setup, "v0.1.0")
	a.SetResults(readings(time.Now()))
	if got := chosen(a.Model()); got != "all" {
		t.Fatalf("History opens on %q", got)
	}
	m := a.SetHistoryFilter("sweeps")
	if chosen(m) != "sweeps" || len(m.History.Rows) != 3 || chosen(a.Model()) != "sweeps" {
		t.Errorf("Sweeps chosen: %q, %d rows", chosen(m), len(m.History.Rows))
	}
	if m = a.SetHistoryFilter("merges"); chosen(m) != "merges" || len(m.History.Rows) != 2 {
		t.Errorf("Merges chosen: %q, %d rows", chosen(m), len(m.History.Rows))
	}
	if got := chosen(New(setup, "v0.1.0").Model()); got != "all" {
		t.Errorf("a new run of the Monitor opens on %q", got)
	}
}

func TestThePoolsPodsAreTheNamesItListsAndAPoolThatCannotBeReadOrMissesAProviderListsNone(t *testing.T) {
	a := New(setup, "")
	if names, ok := a.PoolPods(); ok || names != nil {
		t.Errorf("no reading yet: %v %v", names, ok)
	}
	a.SetResults([]sources.Result{{Name: "pool", Value: sources.Pool{Pods: []sources.PoolPod{{Name: "sample-dev-a"}, {Name: "sample-dev-b"}}}}})
	if names, ok := a.PoolPods(); !ok || len(names) != 2 || names[0] != "sample-dev-a" {
		t.Errorf("the pool's pods: %v %v", names, ok)
	}
	a.SetResults([]sources.Result{{Name: "pool", CantTell: true, Why: "no answer"}})
	if _, ok := a.PoolPods(); ok {
		t.Error("a pool that could not be read is read as an empty list")
	}
	a.SetResults([]sources.Result{{Name: "pool", Value: sources.Pool{Failed: []sources.FailedProvider{{Provider: "runpod"}}}}})
	if _, ok := a.PoolPods(); ok {
		t.Error("a pool that lacks a failed provider's pods is read as a complete list")
	}
}

// Claim: with the logins kept here and nothing to warn of, the page's warnings are an empty list, never null: the page cannot draw null.
func TestTheWarningsAreAnEmptyListNotNullWhenTheLoginsHaveNothingToSay(t *testing.T) {
	at := time.Date(2026, 12, 11, 20, 30, 0, 0, time.UTC)
	a := New(setup, "")
	a.Clock, a.Origin = func() time.Time { return at }, at
	a.Logins = func() []words.LoginState {
		return []words.LoginState{{ID: "chatgpt", Name: "ChatGPT", SignedIn: true, Ends: at.Add(20 * 24 * time.Hour)}}
	}
	a.SetResults(nil)
	data, err := json.Marshal(a.Model())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"warnings":[]`) {
		t.Errorf("the page's warnings are not []: %s", data)
	}
	if a.Model().Settings.OffersLogin != true {
		t.Error("the paid-key switch is drawn where the logins are kept")
	}
}

func TestThePageMayOpenOnlyTheAddressesItsModelGave(t *testing.T) {
	var page Page
	page.Warnings = []words.Warning{{Link: "https://example.org/a"}}
	page.Merges.Pulls.Rows = []words.PullRow{{URL: "https://example.org/pull/5"}}
	links := page.Links()
	if !links["https://example.org/a"] || !links["https://example.org/pull/5"] || links["https://example.org/other"] || links[""] {
		t.Errorf("the model's links are %v", links)
	}
}
