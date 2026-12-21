package sources

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

func mustEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func noWait(context.Context, time.Duration) error { return nil }

func providerNow() time.Time { return time.Date(2026, 12, 4, 10, 8, 0, 0, time.UTC) }

// podNames are the beginnings two listed projects' settings give: "acme" has a review pool, session pods and a landing; "bolt" has its own.
var podNames = PodNamesOf(map[string]project.Facts{
	"acme": {Pods: []project.Pod{{Kind: "review", Begin: "acme-review-"}, {Kind: "session", Begin: "acme-dev-"}, {Kind: "landing", Begin: "acme-ci-"}, {Kind: "trial landing", Begin: "acme-trial-ci-"}}},
	"bolt": {Pods: []project.Pod{{Kind: "review", Begin: "bolt-review-"}, {Kind: "landing", Begin: "bolt-ci-"}}},
})

func pod(id, name, status string, cost float64) string {
	return fmt.Sprintf(`{"id": %q, "name": %q, "status": %q, "cost": %v, "createdAt": "2026-12-04T09:00:00Z", "gpu": {"id": "RTX 4090"}}`, id, name, status, cost)
}

// Claim: each rented machine is counted exactly once: in the Factory's (named, with its project and kind) or in the rest (a count and a cost,
// no name), whichever keys list it, and the two add up to everything the provider lists.
func TestEveryRentedMachineIsCountedExactlyOnceEitherAsTheFactorysOrInTheRest(t *testing.T) {
	pods := []string{
		pod("p-ci", "acme-ci-1", "RUNNING", 0.50),
		pod("p-review", "acme-review-x1", "RUNNING", 0.70),
		pod("p-dev", "acme-dev-plan-1", "STARTING", 0.30),
		pod("p-bolt", "bolt-review-9", "RUNNING", 0.20),
		pod("p-trial", "acme-trial-ci-4", "RUNNING", 0.10),
		pod("p-mine", "something-of-my-own", "RUNNING", 0.40),
		pod("p-foreign", "someone-elses-pod", "RUNNING", 9),
		pod("p-stopped", "acme-ci-9", "EXITED", 0.60),
		pod("p-stopped-rest", "an-old-pod", "EXITED", 0.60),
	}
	page := `{"pods": [` + strings.Join(pods, ",") + `], "pagination": {"hasNextPage": false}}`
	h := &fakeHTTP{routes: map[string]recorded{"GET https://api.runpod.io/v2/pods?limit=100": okReply(page)}}
	d := ProviderDeps{HTTP: h.client(), Wait: noWait, Now: providerNow, Pods: podNames,
		Secrets: secretsOf(map[string]string{"RUNPOD_KEY": "key-one", "RUNPOD_CI_KEY": "key-two"})}
	got, err := ReadMachines(d, "runpod")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, m := range got.Machines {
		kinds[m.ID] = m.Project + "/" + m.Kind
	}
	want := map[string]string{"p-ci": "acme/landing", "p-review": "acme/review", "p-dev": "acme/session", "p-bolt": "bolt/review", "p-trial": "acme/trial landing", "p-stopped": "acme/landing"}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Errorf("the Factory's machines are %v, want %v", kinds, want)
	}
	// Both of the account's keys list the same pods: each is counted once.
	if len(h.seen) != 2 {
		t.Errorf("each key is asked: %v", h.urls())
	}
	if got.Rest.Count != 3 || fmt.Sprintf("%.2f", got.Rest.CostPerHour) != "9.40" {
		t.Errorf("the rest is the three other machines at their running price, the stopped one's disk price being none known: %+v", got.Rest)
	}
	mustEqual(t, "the Factory's cost an hour (the stopped one has no disk price)", fmt.Sprintf("%.2f", got.CostPerHour()), "1.80")
	total := len(got.Machines) + got.Rest.Count
	if total != len(pods) {
		t.Errorf("%d machines listed, %d counted", len(pods), total)
	}
	if !got.Up() {
		t.Error("machines are up")
	}
}

func TestOneProviderFailingIsCantTellForThatProviderOnlyAndABalanceIsAskedWithTheFirstKey(t *testing.T) {
	// Vast's v1 list comes in pages: the second machine is on the page the first one's next_token asks for.
	first := `{"instances": [
	  {"id": 11, "label": "acme-ci-1", "gpu_name": "RTX 3090", "actual_status": "running", "start_date": 1796375000, "dph_total": 0.25}],
	  "next_token": "page two"}`
	second := `{"instances": [
	  {"id": 12, "label": "acme-ci-2", "gpu_name": "RTX 3090", "actual_status": "exited", "dph_total": 0.25, "storage_total_cost": 0.0021},
	  {"id": 13, "label": "not ours", "actual_status": "running", "dph_total": 5}], "next_token": null}`
	h := &fakeHTTP{routes: map[string]recorded{
		"GET https://api.runpod.io/v2/pods?limit=100":                        {status: 500, body: "boom bearer-secret-key"},
		"GET https://console.vast.ai/api/v1/instances/":                      okReply(first),
		"GET https://console.vast.ai/api/v1/instances/?after_token=page+two": okReply(second),
		"GET https://console.vast.ai/api/v0/users/current/":                  okReply(`{"credit": 12.34}`),
		"GET https://api.runpod.io/v2/billing/balance":                       okReply(`{"balanceAmount": 56.7}`),
	}}
	d := ProviderDeps{HTTP: h.client(), Wait: noWait, Now: providerNow, Pods: podNames,
		Secrets: secretsOf(map[string]string{"RUNPOD_KEY": "bearer-secret-key", "VASTAI_ADMIN_API_KEY": "vast-secret-key"})}
	broken := ReadSafely(MachinesSource(d, "runpod"))
	if !broken.CantTell || broken.Why != "RunPod refused the question (500)" || strings.Contains(broken.Detail+broken.Why, "secret") {
		t.Errorf("RunPod failing reads can't tell, in plain words and without its key: %+v", broken)
	}
	fine := ReadSafely(MachinesSource(d, "vastai"))
	machines, _ := Value[Machines](fine)
	if !fine.OK() || len(machines.Machines) != 2 || machines.Machines[0].Status != Running || machines.Machines[1].Status != Stopped || machines.Rest.Count != 1 || machines.Rest.CostPerHour != 5 {
		t.Fatalf("Vast.ai is read although RunPod is not: %+v", fine)
	}
	mustEqual(t, "a stopped machine costs its disk, not its running price", fmt.Sprintf("%.4f", machines.CostPerHour()), "0.2521")
	if age := machines.Machines[0].AgeS; age == nil || *age != float64(providerNow().Unix()-1796375000) {
		t.Errorf("the age of a running instance is since it last started: %v", age)
	}
	for provider, want := range map[string]float64{"runpod": 56.7, "vastai": 12.34} {
		if b, _ := Value[Balance](ReadSafely(BalanceSource(d, provider))); b.Amount != want {
			t.Errorf("%s balance %v, want %v", provider, b.Amount, want)
		}
	}
	for _, r := range h.seen {
		if key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); (key == "vast-secret-key") != strings.Contains(r.URL.Host, "vast.ai") {
			t.Errorf("a provider's key went to the wrong host: %s", r.URL)
		}
	}
	missing := ReadSafely(MachinesSource(ProviderDeps{HTTP: h.client(), Secrets: secretsOf(nil), Now: time.Now}, "vastai"))
	if !missing.CantTell || missing.Why != "VASTAI_ADMIN_API_KEY is not set" {
		t.Errorf("no key: %+v", missing)
	}
}

func TestASessionsPodIsListedWithoutACardAndAtTheProvidersPrice(t *testing.T) {
	cpu := `{"id": "cpu1", "name": "acme-dev-plan-1", "status": "RUNNING", "cost": 0.13, "createdAt": "2026-12-04T09:00:00Z"}` // a CPU pod: no gpu at all
	page := `{"pods": [` + cpu + `, ` + pod("gpu1", "acme-dev-plan-2", "RUNNING", 0.40) + `], "pagination": {"hasNextPage": false}}`
	h := &fakeHTTP{routes: map[string]recorded{"GET https://api.runpod.io/v2/pods?limit=100": okReply(page)}}
	d := ProviderDeps{HTTP: h.client(), Wait: noWait, Now: providerNow, Pods: podNames, Secrets: secretsOf(map[string]string{"RUNPOD_KEY": "k"})}
	got, err := ReadMachines(d, "runpod")
	if err != nil || len(got.Machines) != 2 {
		t.Fatalf("both sessions' pods: %+v %v", got, err)
	}
	for _, m := range got.Machines {
		if m.Kind != "session" || m.AgeS == nil || *m.AgeS != 4080 {
			t.Errorf("%s: %+v", m.ID, m)
		}
	}
	if got.Machines[0].Card != UnknownCard || got.Machines[1].Card != "RTX 4090" {
		t.Errorf("a pod with no card says so: %q, %q", got.Machines[0].Card, got.Machines[1].Card)
	}
	mustEqual(t, "each pod once at the provider's price", fmt.Sprintf("%.2f", got.CostPerHour()), "0.53")
}

// Claim: a name that begins as two pods' do goes to the longer beginning, so a trial's landing pod is never taken for the landing's.
func TestAPodNameIsTakenForTheLongestBeginningThatFitsIt(t *testing.T) {
	names := PodNamesOf(map[string]project.Facts{"acme": {Pods: []project.Pod{{Kind: "landing", Begin: "acme-"}, {Kind: "trial landing", Begin: "acme-trial-"}}}})
	if p, ok := names.Of("acme-trial-ci-1"); !ok || p.Kind != "trial landing" {
		t.Errorf("%+v %v", p, ok)
	}
	if _, ok := names.Of("elsewhere-1"); ok {
		t.Error("a name that begins no listed way is not the Factory's")
	}
}
