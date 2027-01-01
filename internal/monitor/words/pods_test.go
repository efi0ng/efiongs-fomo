package words

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

func podLine(r PodRow) string {
	return strings.Join([]string{r.Dot, r.Name, r.Sub, r.Up, r.Rent, r.Model}, " | ")
}

func podLines(rows []PodRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, podLine(r))
	}
	return out
}

func sessionPod(name string, age float64) sources.Machine {
	return sources.Machine{Provider: "runpod", ID: name, Name: name, Card: "unknown card", Status: sources.Running,
		Kind: "session", AgeS: fp(age), CostPerHour: 0.13}
}

func reviewPod(name string, age float64) sources.Machine {
	m := machine("review", sources.Running, age)
	m.Name, m.ID = name, name
	return m
}

func poolOf(pods ...sources.PoolPod) sources.Result {
	return ok("pool", "Review pool", sources.Pool{Box: "b", Pods: pods})
}

func leased(name, plan string, age int64) sources.PoolPod {
	return sources.PoolPod{Name: name, Provider: "runpod", AgeS: age, Lease: &sources.Lease{Plan: plan, SinceS: 60}}
}

func reportsOf(reports ...sources.PodReport) sources.Result {
	return ok("reports", "Pod reports", sources.Reports{Pods: reports})
}

func bodyOf(b sources.PodBody) *sources.PodBody { return &b }

func yes(v bool) *bool { return &v }

func TestOnePodIsOneRowAndOneCostWhoeverListsItAndWithoutABrokerItSaysCantTell(t *testing.T) {
	if got := CantTell(sources.LoginRefused); got != "login refused" {
		t.Errorf("a refused login: %q", got)
	}
	ci := machine("landing", sources.Running, 240)
	ci.Name, ci.ID = "sample-ci-landing-1", "ci"
	usd := 6.1
	readings := []sources.Result{
		machines(sessionPod("sample-dev-1", 11400), reviewPod("sample-ci-review-1", 480), reviewPod("sample-ci-review-2", 660), ci),
		poolOf(leased("sample-dev-1", "plan-922-stats-page", 11400), leased("sample-ci-review-1", "plan-936-sweep-log", 480),
			leased("sample-ci-review-2", "map-audit", 660), leased("sample-dev-9", "plan-1-failed-provider", 100)),
		reportsOf(sources.PodReport{Job: "sample-dev-1", ReceivedS: 5, Body: bodyOf(sources.PodBody{Working: true, ModelUSD: &usd})}),
		dropletUp, mergingOn(5, ""),
	}
	view := decide(readings...)
	same(t, "a row for each pod: the plan, Map caretaker by its lease, the pull request, a pod only the pool lists",
		podLines(view.Now.Pods.Rows),
		"busy | plan-922-stats-page | Session · working | 3h 10m | $0.41 | ~$6.10",
		"unknown | plan-1-failed-provider | Session · can't tell | 1m | – | can't tell",
		"busy | plan-936-sweep-log | Review | 8m | $0.09 | –",
		"busy | Map caretaker | Audit | 11m | $0.13 | –",
		"busy | PR #5 | Landing · merge run | 4m | $0.05 | –")
	if c := view.Now.Pods.Count; c == nil || *c != 5 || view.Header.Rate != "$2.21" {
		t.Errorf("each pod counts once, at the provider's price: %v %+v", c, view.Header)
	}
	if rows := lines(view.Now.Merging.Rows); len(rows) != 2 {
		t.Errorf("the merging group is as before: %v", rows)
	}
	down := decide(machines(reviewPod("sample-ci-review-1", 900), sessionPod("sample-dev-1", 600)), failed("pool", "Review pool", "no answer"), failed("reports", "Pod reports", "no answer"))
	same(t, "with both answers missing the provider's rows stay and say so", podLines(down.Now.Pods.Rows),
		"unknown | sample-dev-1 | Session · can't tell | 10m | $0.02 | can't tell",
		"unknown | sample-ci-review-1 | Review pool · can't tell · no answer | 15m | $0.17 | –")
	unread := decide(failed("machines_runpod", "RunPod", "boom"), pending("machines_vastai", "Vast.ai"), failed("balance_vastai", "Vast.ai", "x")).Now.Pods
	same(t, "a provider that cannot be read is a line", podLines(unread.Rows), "unknown | RunPod | can't tell · boom | – | – | –", "unknown | Vast.ai | checking… | – | – | –")
	if unread.Count != nil {
		t.Errorf("unread providers give %+v", unread)
	}
	if got := decide().Now.Pods; got.Empty != "No pods" || got.Count == nil || *got.Count != 0 {
		t.Errorf("no pods gives %+v", got)
	}
}

// sessionRow is the row the one session's pod gets from this report (nil: it sent none).
func sessionRow(report *sources.PodReport) PodRow {
	readings := []sources.Result{machines(sessionPod("sample-dev-1", 3600)), reportsOf()}
	if report != nil {
		report.Job = "sample-dev-1"
		readings[1] = reportsOf(*report)
	}
	return decide(readings...).Now.Pods.Rows[0]
}

func TestASessionIsInTheFirstStateItsReportFitsAndAnUnreadableOneIsNeverIdleNorBlocked(t *testing.T) {
	min := func(n int64) int64 { return n * 60 }
	rows := []struct {
		name   string
		report *sources.PodReport
		dot    string
		sub    string
	}{
		{"no report", nil, "unknown", "Session · can't tell"},
		{"a report 4 minutes old", &sources.PodReport{ReceivedS: min(4), Body: bodyOf(sources.PodBody{Working: true})}, "unknown", "Session · can't tell"},
		{"a report not understood", &sources.PodReport{ReceivedS: 5}, "unknown", "Session · can't tell"},
		{"idle 46 minutes (44 and the 2 since it was sent) and all pushed", &sources.PodReport{ReceivedS: min(2), Body: bodyOf(sources.PodBody{IdleS: min(44), Unpushed: yes(false)})}, "bad", "Session · idle 46m · not removed"},
		{"the same with the model thinking: still red, the guard should have removed it", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(50), Unpushed: yes(false), Turn: "running"})}, "bad", "Session · idle 50m · not removed"},
		{"waiting for the tests comes before blocked", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(5), Unpushed: yes(true), Turn: "over", Tests: true})}, "", "Session · waiting for tests"},
		{"an open question is blocked at once, though a program runs", &sources.PodReport{Body: bodyOf(sources.PodBody{Working: true, Turn: "asking"})}, "wait", "Session · blocked"},
		{"a finished turn with unpushed work is blocked", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(2), Unpushed: yes(true), Turn: "over"})}, "wait", "Session · blocked · unpushed"},
		{"a finished turn with everything pushed is only idle, and says when it goes", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(2), Unpushed: yes(false), Turn: "over", GoesInS: func() *int64 { n := min(20); return &n }()})}, "", "Session · idle · goes in 20m"},
		{"files that cannot be read: idle, never blocked", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(2), Unpushed: yes(true)})}, "", "Session · idle · unpushed"},
		{"a program running is working", &sources.PodReport{Body: bodyOf(sources.PodBody{Working: true, Unpushed: yes(true), Tests: true})}, "busy", "Session · working"},
		{"a thinking model is working", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(10), Turn: "running"})}, "busy", "Session · working"},
	}
	for _, r := range rows {
		if got := sessionRow(r.report); got.Dot != r.dot || got.Sub != r.sub {
			t.Errorf("%s: %q %q, want %q %q", r.name, got.Dot, got.Sub, r.dot, r.sub)
		}
	}
	if got := sessionRow(nil); got.Model != "can't tell" || strings.Contains(got.ModelHover, "price") {
		t.Errorf("with no report the price is not the reason: %+v", got)
	}
	if got := decide(machines(sessionPod("sample-dev-1", 3600)), failed("reports", "Pod reports", "no answer")).Now.Pods.Rows[0]; got.Sub != "Session · can't tell" || got.Dot != "unknown" {
		t.Errorf("the broker down: %+v", got)
	}
	usd, zero := 11.4, 0.0
	money := []struct {
		model *float64
		want  string
	}{{&usd, "~$11.40"}, {nil, "can't tell"}, {&zero, "~$0.00"}}
	for _, m := range money {
		if got := sessionRow(&sources.PodReport{Body: bodyOf(sources.PodBody{Working: true, ModelUSD: m.model})}); got.Model != m.want {
			t.Errorf("model cost %v reads %q, want %q", m.model, got.Model, m.want)
		}
	}
}

func warningsOf(view View) []string {
	out := []string{}
	for _, w := range view.Warnings {
		out = append(out, w.Level+" "+w.Title+" "+w.Detail)
	}
	return out
}

func TestASessionIdleOver45MinutesWarnsRedWhenEverythingIsPushedAndAmberWithUnpushedWorkAndNeverWhenItIsNotKnown(t *testing.T) {
	min := func(n int64) int64 { return n * 60 }
	pod := machines(sessionPod("sample-dev-1", 7200))
	named := poolOf(leased("sample-dev-1", "plan-817-pod-progress", 7200))
	cases := []struct {
		name   string
		report *sources.PodReport
		want   []string
		red    bool
	}{
		{"pushed", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(52), Unpushed: yes(false), Turn: "over"})},
			[]string{"red 1 pod should be gone. plan-817-pod-progress: idle 52m, everything pushed."}, true},
		{"unpushed and blocked", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(72), Unpushed: yes(true), Turn: "over"})},
			[]string{"amber 1 session is blocked. plan-817-pod-progress: idle 1h 12m, unpushed."}, false},
		{"unpushed, not blocked (the turn never ended)", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(72), Unpushed: yes(true), Turn: "running"})},
			[]string{"amber 1 session is idle. plan-817-pod-progress: idle 1h 12m, unpushed."}, false},
		{"unpushed not known", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(72), Turn: "over"})}, []string{}, false},
		{"idle only 44 minutes", &sources.PodReport{Body: bodyOf(sources.PodBody{IdleS: min(44), Unpushed: yes(false)})}, []string{}, false},
		{"a report 10 minutes old says nothing of the pod", &sources.PodReport{ReceivedS: min(10), Body: bodyOf(sources.PodBody{IdleS: min(72), Unpushed: yes(false)})}, []string{}, false},
		{"a report not understood", &sources.PodReport{}, []string{}, false},
	}
	for _, c := range cases {
		c.report.Job = "sample-dev-1"
		view := decide(pod, named, reportsOf(*c.report))
		same(t, c.name, warningsOf(view), c.want...)
		for _, w := range view.Warnings {
			if want := map[bool][]string{true: {"drop:sample-dev-1"}, false: {}}[w.Level == Red]; len(w.Actions) != len(want) || (len(want) == 1 && w.Actions[0].ID != want[0]) {
				t.Errorf("%s: the red warning drops its pod, the amber has no button (removing would lose the work): %+v", c.name, w)
			}
		}
		if (view.Header.Colour == Red) != c.red {
			t.Errorf("%s: header %q, red wanted %v (an amber warning never turns it red)", c.name, view.Header.Colour, c.red)
		}
	}
	same(t, "the broker down: no idle warning", warningsOf(decide(pod, named, failed("reports", "Pod reports", "no answer"))))
	same(t, "no report for the pod: no idle warning", warningsOf(decide(pod, named, reportsOf())))
}

func TestAReviewOrAuditPodIdleOver30MinutesWarnsAndNeverWhileLeased(t *testing.T) {
	idle := func(name string, s int64) sources.PoolPod {
		return sources.PoolPod{Name: name, Provider: "runpod", AgeS: 4000, IdleS: s}
	}
	a, b := reviewPod("sample-ci-review-a", 4000), reviewPod("sample-ci-review-b", 4000)
	held := leased(b.Name, "map-caretaker", 4000)
	held.IdleS = 31 * 60 // idle by the clock, but a lease holds it
	view := decide(machines(a, b), poolOf(idle(a.Name, 31*60), held))
	same(t, "the idle one only", warningsOf(view), "red 1 pod should be gone. sample-ci-review-a: idle 31m.")
	if view.Header.Colour != Red || view.Now.Pods.Rows[0].Dot != "bad" {
		t.Errorf("header %q, row %+v", view.Header.Colour, view.Now.Pods.Rows[0])
	}
	same(t, "30 minutes is not over", warningsOf(decide(machines(a), poolOf(idle(a.Name, 30*60)))))
	same(t, "a pool that cannot tell warns of nothing", warningsOf(decide(machines(a), failed("pool", "Review pool", "no answer"))))
}

func TestTheMachineRulesNeverJudgeASessionsOrAPoolPod(t *testing.T) {
	readings := []sources.Result{machines(sessionPod("sample-dev-1", 20000), reviewPod("sample-ci-review-1", 20000)),
		reportsOf(sources.PodReport{Job: "sample-dev-1", Body: bodyOf(sources.PodBody{Working: true})}), poolOf(leased("sample-ci-review-1", "p", 20000))}
	view := decide(readings...)
	same(t, "nothing is judged though no merge run goes on", warningsOf(view))
	if got := removable(view); got != "" || len(view.Now.Pods.Rows) != 2 {
		t.Errorf("no removal for a session's or a pool pod; rows %d: %q", len(view.Now.Pods.Rows), got)
	}
	if got := removeActions([]sources.Machine{sessionPod("sample-dev-1", 600)}); len(got) != 0 {
		t.Errorf("a session's pod is not a machine to remove: %v", got)
	}
}

func TestAStoppedSessionSaysWhyAndAPlanPodsModelCostIsPlanUseAndAReportWithoutTheNewFieldsReadsAsToday(t *testing.T) {
	usd := 3.2
	row := func(b sources.PodBody) PodRow {
		return sessionRow(&sources.PodReport{ReceivedS: 5, Body: bodyOf(b)})
	}
	if r := row(sources.PodBody{IdleS: 60, Turn: "over", Stopped: "limit", ModelUSD: &usd}); r.Sub != "Session · plan limit" || r.Dot != "bad" {
		t.Errorf("the plan's limit: %+v", r)
	}
	if r := row(sources.PodBody{IdleS: 60, Turn: "over", Stopped: "login"}); r.Sub != "Session · no token" || strings.Contains(r.Sub, "sign") {
		t.Errorf("a refused login says no token and does not ask for a sign-in: %+v", r)
	}
	if r := row(sources.PodBody{Working: true, OnPlan: true, ModelUSD: &usd}); r.Model != "~$3.20 S" || r.ModelHover != planUse {
		t.Errorf("a pod on the plan shows its estimate marked S: %+v", r)
	}
	if r := row(sources.PodBody{Working: true, Harness: "claude", OnPlan: true}); r.Model != "can't tell" {
		t.Errorf("an unreadable claude pod (plan mark, no providers, no figure) is not all plan use: %+v", r)
	}
	if r := row(sources.PodBody{Working: true, ModelUSD: &usd}); r.Model != "~$3.20" || r.Sub != "Session · working" {
		t.Errorf("a report without the new fields reads as it did: %+v", r)
	}
	if stale := sessionRow(&sources.PodReport{ReceivedS: 600, Body: bodyOf(sources.PodBody{Stopped: "limit", OnPlan: true})}); stale.Sub != "Session · can't tell" || stale.Model != "can't tell" {
		t.Errorf("a stopped report that is not news is can't tell: %+v", stale)
	}
}

func TestASessionsModelCostIsItsMoneyEntriesAndItsPlanUseIsAnEstimateMarkedS(t *testing.T) {
	on, off := true, false
	row := func(providers map[string]sources.ModelSpend) PodRow {
		return sessionRow(&sources.PodReport{ReceivedS: 5, Body: bodyOf(sources.PodBody{Working: true, OnPlan: true, Providers: providers})})
	}
	both := row(map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {USD: 2.5, Plan: &off}})
	if both.Model != "~$2.50 + ~$9.00 S" || strings.Contains(both.ModelHover, "isn't billed") {
		t.Errorf("money and plan use: %+v", both)
	}
	if r := row(map[string]sources.ModelSpend{"anthropic": {USD: 0, Unpriced: true, Plan: &on}, "openai": {USD: 2.5, Plan: &off}}); r.Model != "~$2.50 + ? S" {
		t.Errorf("money and an unpriced plan model: %+v", r)
	}
	if r := row(map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {USD: 0, Unpriced: true, Plan: &on}}); r.Model != "~$9.00 S" || r.ModelHover != "Partly known: a model has no price" {
		t.Errorf("only plan entries, an unpriced one among them: %+v", r)
	}
	if r := row(map[string]sources.ModelSpend{"anthropic": {USD: 9, Plan: &on}, "openai": {USD: 1, Unpriced: true, Plan: &off}}); r.Model != "can't tell" {
		t.Errorf("an unpriced money model: %+v", r)
	}
	if r := row(map[string]sources.ModelSpend{"openai": {USD: 4}}); r.Model != "~$4.00 S" { // no per-provider mark: the top-level plan, as before
		t.Errorf("a report without the marks reads by its top-level plan: %+v", r)
	}
}
