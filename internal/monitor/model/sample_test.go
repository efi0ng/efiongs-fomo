package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// sampleFile is the model the page is drawn from in the headless-browser probe that looks at the page at 360 px: the test below checks the
// Go code makes exactly it, so the page is never measured on a model Go would not send. It holds three-digit Tests and Other counts and a long
// "not Factory" figure, the widest words the header has.
const sampleFile = "testdata/sample_model.json"

// hostileFile is the same readings with markup in the second pod's name and its second line; the page must draw it as text. Go puts the
// markup in, so the file is never edited by hand.
const hostileFile = "testdata/hostile_model.json"

const hostileMarkup = `<img src=x onerror="runAction('drop:sample-dev-2')">`

func fp(x float64) *float64 { return &x }

func sampleSetup() words.Setup {
	facts := map[string]project.Facts{"app": {Pods: []project.Pod{{Kind: "review", Begin: "sample-ci-review-"}, {Kind: "session", Begin: "sample-dev-"},
		{Kind: "landing", Begin: "sample-ci-landing-"}}}}
	return words.Setup{Names: sources.PodNamesOf(facts), Projects: []string{"app"}, BoxProject: "app",
		Factory: words.Factory{Monitor: words.Release{Tag: "v0.1.0", Newest: "v0.1.0"}, Packages: []words.PackageRelease{{Project: "app", Release: words.Release{Tag: "v2.3.2", Newest: "v2.3.2"}}}}}
}

func sampleReadings(created time.Time, markup string) []sources.Result {
	secondPlan, secondDetail := "plan-817-pod-progress", []string(nil)
	if markup != "" {
		secondPlan, secondDetail = markup, []string{markup}
	}
	ok := func(name, label string, v any) sources.Result {
		return sources.Result{Name: name, Label: label, Value: v}
	}
	scoped := func(kind, label string, v any) sources.Result { return ok(sources.SourceName(kind, "app"), label, v) }
	pr := func(number int, plan, approved, state, detail string) sources.OpenPull {
		var p githubapp.Pull
		p.Number, p.Head.SHA, p.Head.Ref, p.Base.Ref = number, "sha", "wip/"+plan, "main"
		p.HTMLURL = fmt.Sprintf("https://github.com/example-org/sample-app/pull/%d", number)
		open := sources.OpenPull{Pull: p}
		if approved != "" {
			open.Pull.Reviews = []githubapp.Review{{ID: 1, State: "APPROVED", CommitID: "sha", SubmittedAt: created}}
			open.Pull.Reviews[0].User.Login = "owner"
			open.Approval = created
		}
		if state != "" {
			open.Statuses = []githubapp.Status{{State: state, Description: detail}}
		}
		return open
	}
	pod := func(id string, age float64) sources.Machine {
		return sources.Machine{Provider: "runpod", ID: id, Name: "sample-dev-" + id, Status: sources.Running, Project: "app", Kind: "session", AgeS: fp(age), CostPerHour: 0.13}
	}
	lease := func(plan string, since int64) *sources.Lease { return &sources.Lease{Plan: plan, SinceS: since} }
	body := func(work bool, idleS int64, unpushed bool, turn string, usd float64, detail ...string) *sources.PodBody {
		return &sources.PodBody{Working: work, IdleS: idleS, Unpushed: &unpushed, Detail: detail, Turn: turn, ModelUSD: &usd}
	}
	return []sources.Result{
		ok("droplet", "Droplet sample-ci", sources.Droplet{Up: true, UpSeconds: 5400, Place: "s-1vcpu-1gb · lon1", CostPerHour: 0.00893, CostSoFar: fp(0.0134), CreatedAt: created}),
		ok("droplet_merge", "Droplet merge run", sources.DropletMerge{Up: true}),
		ok("droplet_tools", "Droplet tooling", sources.DropletTools{}),
		ok("machines_runpod", "RunPod", sources.Machines{Machines: []sources.Machine{pod("1", 11400), pod("2", 18120), pod("3", 8100), pod("4", 600)},
			Rest: sources.Rest{Count: 7, CostPerHour: 123.45}}),
		ok("machines_vastai", "Vast.ai", sources.Machines{}),
		ok("balance_runpod", "RunPod", sources.Balance{Amount: 14.9}),
		ok("balance_vastai", "Vast.ai", sources.Balance{Amount: 6.1}),
		ok("pool", "Review pool", sources.Pool{Box: "b", Pods: []sources.PoolPod{
			{Name: "sample-dev-1", Provider: "runpod", AgeS: 11400, Lease: lease("plan-922-stats-page", 11400)},
			{Name: "sample-dev-2", Provider: "runpod", AgeS: 18120, Lease: lease(secondPlan, 18120)},
			{Name: "sample-dev-3", Provider: "runpod", AgeS: 8100, Lease: lease("plan-930-prune-cards", 8100)},
			{Name: "sample-dev-4", Provider: "runpod", AgeS: 600, Lease: lease("plan-940-no-report", 600)}}}),
		ok("reports", "Pod reports", sources.Reports{Pods: []sources.PodReport{
			{Job: "sample-dev-1", ReceivedS: 20, Body: body(true, 0, false, "running", 6.1)},
			{Job: "sample-dev-2", ReceivedS: 20, Body: body(false, 4300, true, "asking", 11.4, secondDetail...)},
			{Job: "sample-dev-3", ReceivedS: 20, Body: body(false, 3100, false, "over", 4.2)}}}),
		scoped("spend", "Today's pod runs", sources.SpendToday{Cap: 1000, ModelCap: 2000, Spent: 412.5, Kinds: []results.Spend{
			{Kind: "merges", Cost: 150, Runs: 123}, {Kind: "tests", Cost: 100, Runs: 456}, {Kind: "scheduled", Cost: 162.5, Runs: 789}}}),
		scoped("pulls", "Pull requests", sources.PullRequests{Project: "app", Owner: "owner", Target: "main", Landing: true, Pulls: []sources.OpenPull{
			pr(5, "plan-218-the-monitor-window", "x", "pending", "running the tests, 45% · 6 min"), pr(231, "plan-197-drop-pi", "", "success", ""),
			pr(6, "plan-300-next", "x", "success", "")}}),
		scoped("merged", "Merged pull requests", sources.MergedPullRequests{Project: "app", PRs: []sources.MergedPullRequest{
			{Number: 9, Plan: "plan-9-demo", URL: "https://github.com/example-org/sample-app/pull/9", MergedAt: created.Add(-5 * time.Hour), Base: "main", IntoTarget: true, Landed: true,
				Cost: fp(0.55), Seconds: fp(335)}}}),
		scoped("sweeps", "Sweeps", sources.Sweeps{Project: "app"}),
		scoped("release", "Newest release", sources.Releases{Project: "app"}),
		scoped("pod_records", "Pod records", sources.PodRecords{Project: "app", Repo: "example-org/sample-app"}),
		ok("activity", "Last command", sources.Activity{}),
		{Name: "account", Label: "fomo-factory account", Absent: true},
	}
}

// sampleAt is the moment the sample and every variant are made at.
var sampleAt = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func sampleModel(t *testing.T, markup string) []byte {
	t.Helper()
	return modelOf(t, sampleSetup(), sampleReadings(sampleAt.Add(-90*time.Minute), markup))
}

// modelOf is the model the code makes from the setup and readings, as the JSON the page is sent.
func modelOf(t *testing.T, setup words.Setup, readings []sources.Result) []byte {
	t.Helper()
	at := sampleAt
	a := New(setup, "v0.1.0")
	a.Clock, a.Origin = func() time.Time { return at }, at
	a.Logins = func() []words.LoginState {
		return []words.LoginState{{ID: "chatgpt", Name: "ChatGPT"}, {ID: "claude", Name: "Claude", SignedIn: true, Saved: at.Add(-363 * 24 * time.Hour), Ends: at.Add(48 * time.Hour)}}
	}
	a.SetResults(readings)
	got, err := json.MarshalIndent(a.Model(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(got, '\n')
}

func keepEqual(t *testing.T, file string, got []byte) {
	t.Helper()
	if os.Getenv("UPDATE_SAMPLE") != "" {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s is not what the model is now; run the test with UPDATE_SAMPLE=1 to write it, then read the diff", file)
	}
}

func TestTheHostileModelTheBrowserTestsDrawIsTheOneGoProduces(t *testing.T) {
	got := sampleModel(t, hostileMarkup)
	keepEqual(t, hostileFile, got)
	if !strings.Contains(string(got), "onerror") {
		t.Error("the hostile model holds no markup")
	}
}

func TestTheModelTheHeadlessBrowserProbeDrawsIsTheOneGoProduces(t *testing.T) {
	got := sampleModel(t, "")
	keepEqual(t, sampleFile, got)
	for _, widest := range []string{"+ $123.45 not Factory", `"count": "789"`, `"balance": "RunPod $14.90 · Vast.ai $6.10"`} {
		if !strings.Contains(string(got), widest) {
			t.Errorf("the sample no longer holds %s", widest)
		}
	}
}
