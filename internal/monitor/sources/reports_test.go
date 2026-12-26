package sources

import (
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"

	"github.com/nats-io/nats.go"
)

func serveReports(t *testing.T, b poolBroker, body string) {
	t.Helper()
	sub, err := b.nc.Subscribe(reportsSubject, func(m *nats.Msg) { _ = m.Respond([]byte(body)) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	if err := b.nc.Flush(); err != nil {
		t.Fatal(err)
	}
}

const goodReport = `{"v":1,"kind":"dev","every_s":60,"body":{"state":"idle","idle_s":3000,"unpushed":true,"unpushed_detail":["x"],"goes_in_s":null,"removing":false,
 "status":{"turn":"asking","tests":true,"model":{"usd":6.1,"unpriced":[]}}}}`

func TestTheReportsAreReadOnTheMonitorLoginAndAShapeNotUnderstoodIsUnreadableNeverGuessed(t *testing.T) {
	b := startBroker(t)
	serveReports(t, b, `{"ok":true,"reports":[
	 {"job":"acme-dev-1","kind":"dev","received_s":12,"report":`+goodReport+`},
	 {"job":"acme-dev-2","kind":"dev","received_s":30,"report":{"v":1,"kind":"dev","every_s":60,"body":{"state":"idle","idle_s":10,"unpushed":null,"goes_in_s":600,"removing":true,
	   "status":{"turn":"later","model":{"usd":3,"unpriced":["gpt-x"]}}}}},
	 {"job":"acme-dev-3","kind":"dev","received_s":5,"report":{"v":1,"kind":"dev","body":{"state":"asleep","idle_s":10}}},
	 {"job":"acme-dev-4","kind":"dev","received_s":5,"report":{"v":2,"kind":"dev","body":{"state":"idle","idle_s":10}}},
	 {"job":"acme-dev-5","kind":"dev","received_s":5,"report":{"v":1,"kind":"dev","body":{"state":"working","idle_s":-4}}},
	 {"job":"acme-dev-6","kind":"dev","received_s":5,"report":{"v":1,"kind":"dev","body":{"state":"working","idle_s":0,"status":"not an object"}}},
	 {"job":"other","kind":"merge","received_s":5,"report":{"v":1,"kind":"merge","body":{}}}]}`)
	got, ok := Value[Reports](ReadSafely(ReportsSource(b.deps(b.login), nil)))
	if !ok || len(got.Pods) != 6 {
		t.Fatalf("every dev report is listed, other kinds are not: %+v", got)
	}
	one := got.Of("acme-dev-1").Body
	if one == nil || one.Working || one.IdleS != 3000 || one.Unpushed == nil || !*one.Unpushed || one.Turn != "asking" || !one.Tests || len(one.Detail) != 1 || one.Detail[0] != "x" || one.ModelUSD == nil || *one.ModelUSD != 6.1 {
		t.Errorf("a whole report: %+v", one)
	}
	if got.Of("acme-dev-1").ReceivedS != 12 {
		t.Errorf("how long ago it was sent: %+v", got.Of("acme-dev-1"))
	}
	two := got.Of("acme-dev-2").Body
	if two == nil || two.Unpushed != nil || two.GoesInS == nil || *two.GoesInS != 600 || !two.Removing || two.Turn != "" || two.Tests || two.ModelUSD != nil {
		t.Errorf("unknowns stay unknown (an unpriced model gives no cost, an odd turn none): %+v", two)
	}
	for _, job := range []string{"acme-dev-3", "acme-dev-4", "acme-dev-5"} {
		if r := got.Of(job); r == nil || r.Body != nil {
			t.Errorf("%s: a state, version or idle time not understood is unreadable: %+v", job, r)
		}
	}
	if r := got.Of("acme-dev-6").Body; r == nil || !r.Working || r.Turn != "" || r.Tests {
		t.Errorf("a status that is not an object is as no status: %+v", r)
	}
	if got.Of("other") != nil || got.Of("acme-dev-9") != nil {
		t.Error("only a dev report is kept, and none is made up")
	}
}

func TestNoAnswerAnErrorAnswerOrNothingUnderstoodIsCantTellForTheReports(t *testing.T) {
	for name, body := range map[string]string{"no answer": "", "an error answer": `{"ok":false,"error":"not for this login"}`, "not json": `<html>`} {
		b := startBroker(t)
		if body != "" {
			serveReports(t, b, body)
		}
		if r := ReadSafely(ReportsSource(b.deps(b.login), nil)); !r.CantTell || r.Value != nil {
			t.Errorf("%s: %+v", name, r)
		}
	}
	b := startBroker(t)
	serveReports(t, b, `{"ok":true}`)
	if got, ok := Value[Reports](ReadSafely(ReportsSource(b.deps(b.login), nil))); !ok || len(got.Pods) != 0 {
		t.Errorf("no report at all is an empty list, not a failure: %+v", got)
	}
}

func TestTheHarnessTheProvidersAndTheDaysOfAStatusLineAreReadAndALineWithoutThemStillReads(t *testing.T) {
	body := func(model string) *PodBody {
		return podBody([]byte(`{"v":1,"kind":"dev","body":{"state":"idle","idle_s":5,"status":{"model":` + model + `}}}`))
	}
	got := body(`{"usd":3.5,"unpriced":[],"harness":"claude","providers":{"anthropic":{"usd":3.5,"unpriced":false},"openai":{"usd":0,"unpriced":true}},
	 "days":{"2026-12-10":{"anthropic":{"usd":1,"unpriced":false}},"2026-12-11":{}}}`)
	if got == nil || got.Harness != "claude" || got.Providers["anthropic"].USD != 3.5 || !got.Providers["openai"].Unpriced || got.Days["2026-12-10"]["anthropic"].USD != 1 ||
		len(got.Days["2026-12-11"]) != 0 || got.ModelUSD == nil {
		t.Errorf("the new keys: %+v", got)
	}
	if old := body(`{"usd":3.5,"unpriced":[]}`); old == nil || old.Harness != "" || old.Providers != nil || old.Days != nil || old.ModelUSD == nil || *old.ModelUSD != 3.5 {
		t.Errorf("a line from before them: %+v", old)
	}
	if odd := body(`{"harness":"emacs"}`); odd == nil || odd.Harness != "" {
		t.Errorf("a harness that is not one of the three is none: %+v", odd)
	}
}

func TestAReportWithoutTheProvidersOwnMarksTakesTheTopLevelPlanForEach(t *testing.T) {
	body := func(status string) *PodBody {
		return podBody([]byte(`{"v":1,"kind":"dev","body":{"state":"idle","idle_s":5,"status":` + status + `}}`))
	}
	providers := `"model":{"usd":5,"unpriced":[],"providers":{"openai":{"usd":5,"unpriced":false}}}`
	if on := body(`{"plan":true,` + providers + `}`); !on.PlanOf(on.Providers["openai"]) || on.Spend().Money {
		t.Errorf("an older line on the plan: %+v", on)
	}
	if paid := body(`{"plan":false,` + providers + `}`); paid.PlanOf(paid.Providers["openai"]) || paid.Spend().USD != 5 {
		t.Errorf("an older line on the paid key: %+v", paid)
	}
	if marked := body(`{"plan":false,"model":{"providers":{"openai":{"usd":5,"unpriced":false,"plan":true}}}}`); !marked.PlanOf(marked.Providers["openai"]) {
		t.Errorf("an entry's own mark wins: %+v", marked)
	}
}

func TestTheSharedSampleOfADevPodsStatusLineReadsWithItsHarnessProvidersAndDays(t *testing.T) {
	line := formats.Sample(t, "dev-pod-status.json")
	got := podBody([]byte(`{"v":1,"kind":"dev","body":{"state":"idle","idle_s":5,"status":` + line + `}}`))
	if got == nil || got.Harness != "claude" || got.Turn != "asking" || !got.Tests || got.Providers["anthropic"].USD != 24 || !got.Providers["openai"].Unpriced ||
		got.Days["2026-12-10"]["anthropic"].USD != 4 || !got.Days["2026-12-11"]["anthropic"].Unpriced {
		t.Errorf("the status line the Python writer's sample holds: %+v", got)
	}
	// The sample is a Claude session on the paid route: Anthropic plan use, OpenAI money, in the providers and in the days alike.
	if !got.PlanOf(got.Providers["anthropic"]) || got.PlanOf(got.Providers["openai"]) || got.PlanOf(got.Days["2026-12-10"]["openai"]) || !got.PlanOf(got.Days["2026-12-11"]["anthropic"]) {
		t.Errorf("the marks the writer's sample holds: %+v", got)
	}
	if sp := got.Spend(); sp.USD != 0 || !sp.Partial || !sp.Money || !sp.Plan {
		t.Errorf("the sample's money part is OpenAI's unpriced model, its plan part Anthropic's: %+v", sp)
	}
}

func TestWhyASessionStoppedAndWhetherItRunsOnThePlanAreReadAndAnOlderLineReadsAsToday(t *testing.T) {
	body := func(status string) *PodBody {
		return podBody([]byte(`{"v":1,"kind":"dev","body":{"state":"idle","idle_s":5,"status":` + status + `}}`))
	}
	if got := body(`{"turn":"over","stopped":"limit","plan":true}`); got == nil || got.Stopped != "limit" || !got.OnPlan {
		t.Errorf("the new fields: %+v", got)
	}
	if got := body(`{"stopped":"login"}`); got.Stopped != "login" || got.OnPlan {
		t.Errorf("a refused login: %+v", got)
	}
	for _, old := range []string{`{"turn":"over","tests":false}`, `{"stopped":null,"plan":false}`, `{"stopped":"quota","plan":"yes"}`} {
		if got := body(old); got == nil || got.Stopped != "" || got.OnPlan {
			t.Errorf("%s reads as today: %+v", old, got)
		}
	}
	sample := podBody([]byte(`{"v":1,"kind":"dev","body":{"state":"idle","idle_s":5,"status":` + formats.Sample(t, "dev-pod-status.json") + `}}`))
	if sample == nil || sample.Stopped != "" || !sample.OnPlan {
		t.Errorf("the Python writer's sample: %+v", sample)
	}
}
