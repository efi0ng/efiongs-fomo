package sources

import (
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

// broker is an in-process nats-server on a random loopback port with one login, and a pool service answering pods.list with what
// *answer holds (nothing is answered while it is nil).
type poolBroker struct {
	url  string
	nc   *nats.Conn
	body *[]byte
}

// monitorLogin is the one login the broker of these tests knows.
var monitorLogin, monitorUser = pooltest.NewLogin("monitor")

func startBroker(t *testing.T) poolBroker {
	t.Helper()
	s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
		Nkeys: []*server.NkeyUser{monitorUser}})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	if !s.ReadyForConnections(2 * time.Second) {
		t.Fatal("the in-process broker did not start")
	}
	t.Cleanup(s.Shutdown)
	nc, err := monitorLogin.Connect(s.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	body := new([]byte)
	return poolBroker{url: s.ClientURL(), nc: nc, body: body}
}

// serve answers pods.list with body; the subscription is flushed to the server before it returns, so no request can beat it.
func (b poolBroker) serve(t *testing.T, body string) {
	t.Helper()
	*b.body = []byte(body)
	sub, err := b.nc.Subscribe(pool.SubjectList, func(m *nats.Msg) { _ = m.Respond(*b.body) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })
	if err := b.nc.Flush(); err != nil {
		t.Fatal(err)
	}
}

func (b poolBroker) deps(login func() (broker.Login, error)) PoolDeps {
	return PoolDeps{Login: login, Dial: DialNATS, Wait: time.Second}
}

func (b poolBroker) login() (broker.Login, error) {
	return broker.Login{URL: b.url, Sign: monitorLogin}, nil
}

const poolAnswer = `{"protocol":1,"box":"box-a","pods":[
 {"name":"acme-review-aaa","provider":"runpod","status":"running","age_s":600,"idle_s":0,"cost_per_hour":0.8,"cost":0.13,
  "leased":{"plan":"plan-1-x","branch":"wip/plan-1-x","since_s":120}},
 {"name":"acme-review-bbb","provider":"vast","status":"idle","age_s":300,"idle_s":240,"cost_per_hour":0.5,"cost":0.04,
  "ended":[{"plan":"plan-2-y","branch":"","run":"20261211-100000-review-1","cost":0.2,"trial":true,"ran":{"result":"ran","harness":"pi","model":"gpt-5.2","model_usd":0.4}}]}]}`

func TestAnAnswerGivesEveryPodWithAllItsFields(t *testing.T) {
	b := startBroker(t)
	b.serve(t, poolAnswer)
	r := ReadSafely(PoolSource(b.deps(b.login)))
	got, ok := Value[Pool](r)
	if !ok {
		t.Fatalf("an answer reads: %+v", r)
	}
	want := []PoolPod{
		{"acme-review-aaa", "runpod", "running", 600, 0, 0.8, 0.13, &Lease{"plan-1-x", "wip/plan-1-x", 120}, "", nil},
		{"acme-review-bbb", "vast", "idle", 300, 240, 0.5, 0.04, nil, "", nil},
	}
	if got.Box != "box-a" || got.NewBox || len(got.Pods) != 2 {
		t.Fatalf("got %+v", got)
	}
	for i, p := range got.Pods {
		w := want[i]
		if p.Name != w.Name || p.Provider != w.Provider || p.Status != w.Status || p.AgeS != w.AgeS || p.IdleS != w.IdleS || p.CostPerHour != w.CostPerHour || p.Cost != w.Cost {
			t.Errorf("pod %d: %+v, want %+v", i, p, w)
		}
		if (p.Lease == nil) != (w.Lease == nil) || (w.Lease != nil && *p.Lease != *w.Lease) {
			t.Errorf("pod %d lease: %+v, want %+v", i, p.Lease, w.Lease)
		}
	}
	ended := got.Pods[1].Ended
	if len(got.Pods[0].Ended) != 0 || len(ended) != 1 || ended[0].Plan != "plan-2-y" || ended[0].Run != "20261211-100000-review-1" || ended[0].Cost != 0.2 || !ended[0].Trial ||
		ended[0].Ran == nil || *ended[0].Ran != (PodRan{"ran", "pi", "gpt-5.2", 0.4, ""}) {
		t.Errorf("the leases already ended on a pod: %+v", got.Pods)
	}
}

func TestNoAnswerNoCredentialsOrAnUnknownProtocolIsCantTell(t *testing.T) {
	noLogin := func() (broker.Login, error) { return broker.Login{}, broker.ErrNoLogin }
	dialled := false
	cases := map[string]struct {
		deps func(b poolBroker) PoolDeps
		body string // answered when not empty; otherwise nobody answers
		why  string
	}{
		"no answer": {deps: func(b poolBroker) PoolDeps { return b.deps(b.login) }, why: "the pool did not answer"},
		"no credentials": {deps: func(poolBroker) PoolDeps {
			return PoolDeps{Login: noLogin, Dial: func(broker.Login) (Requester, error) { dialled = true; return nil, errors.New("never") }}
		}, why: "no broker login on this PC"},
		"wrong protocol": {deps: func(b poolBroker) PoolDeps { return b.deps(b.login) }, body: `{"protocol":2,"box":"x","pods":[{"name":"acme-review-aaa"}]}`,
			why: "the pool speaks another protocol version"},
		"an error reply": {deps: func(b poolBroker) PoolDeps { return b.deps(b.login) }, body: `{"protocol":1,"box":"x","error":"bucket gone","pods":[]}`,
			why: "the pool could not list its pods"},
	}
	for name, c := range cases {
		b := startBroker(t) // its own broker: another case's responder never answers this one
		if c.body != "" {
			b.serve(t, c.body)
		}
		r := ReadSafely(PoolSource(c.deps(b)))
		if !r.CantTell || r.Why != c.why || r.Value != nil {
			t.Errorf("%s: want can't tell %q, got %+v", name, c.why, r)
		}
	}
	if dialled {
		t.Error("with no login the broker is never dialled")
	}
}

func TestRowsOfAnEarlierBoxAreDroppedAndTheNewBoxIsSaid(t *testing.T) {
	b := startBroker(t)
	b.serve(t, poolAnswer)
	source := PoolSource(b.deps(b.login))
	if first, ok := Value[Pool](ReadSafely(source)); !ok || first.NewBox || len(first.Pods) != 2 {
		t.Fatalf("the first answer: %+v", first)
	}
	*b.body = []byte(`{"protocol":1,"box":"box-b","pods":[{"name":"acme-review-ccc","provider":"runpod","status":"starting"}]}`)
	second, ok := Value[Pool](ReadSafely(source))
	if !ok || !second.NewBox || second.Box != "box-b" || len(second.Pods) != 1 || second.Pods[0].Name != "acme-review-ccc" {
		t.Errorf("a new box: only its own rows, flagged: %+v", second)
	}
	third, _ := Value[Pool](ReadSafely(source))
	if third.NewBox {
		t.Error("the same box again is not new")
	}
}

// acmePods are the beginnings of a central Droplet's pod names.
var acmePods = PodNamesOf(&project.Box{Pods: []project.Pod{{Kind: "review", Begin: "acme-review-"}, {Kind: "session", Begin: "acme-session-"},
	{Kind: "landing", Begin: "acme-ci-"}}})

func TestPoolRowsJoinTheProviderRowsByNameAndCostIsCountedOnceFromTheProvider(t *testing.T) {
	pod := func(name string, price float64) Machine {
		return Machine{Provider: "runpod", ID: "id-" + name, Name: name, Status: Running, Kind: "review", CostPerHour: price}
	}
	machines := []Machine{pod("acme-review-aaa", 0.8), pod("acme-review-bbb", 0.5),
		{Provider: "runpod", ID: "ci", Name: "acme-ci-1", Status: Running, Kind: "landing", CostPerHour: 1.0}}
	answer := &Pool{Box: "a", Pods: []PoolPod{
		{Name: "acme-review-aaa", CostPerHour: 9.99, Cost: 7, Lease: &Lease{Plan: "p"}}, // the pool's own price is never added
		{Name: "acme-review-gone", CostPerHour: 9.99}}}
	rows := JoinPool(machines, answer, acmePods)
	if len(rows) != 3 {
		t.Fatalf("two provider pods (the CI machine is no pool pod) and one pool-only pod: %+v", rows)
	}
	total := 0.0
	for _, r := range rows {
		if r.Kind != "review" {
			t.Errorf("%s says %q: a pool pod is a review pod, and gets no Remove button", r.Name, r.Kind)
		}
		total += r.CostPerHour()
	}
	if total != 1.3 {
		t.Errorf("cost per hour %v: each pod once at the provider's price", total)
	}
	if rows[0].Detail == nil || rows[0].Detail.Lease == nil || rows[1].Detail != nil || rows[2].Machine != nil {
		t.Errorf("detail joined by name: %+v", rows)
	}
	if rows = JoinPool(machines, nil, acmePods); len(rows) != 2 || rows[0].Detail != nil || rows[0].CostPerHour() != 0.8 {
		t.Errorf("with the broker down the provider's rows still count: %+v", rows)
	}
}

func TestALandingPodTheBrokerListsIsNotAPoolRowAsWellAsTheCIMachinesRow(t *testing.T) {
	landing := "acme-ci-demo-ab12cd"
	machines := []Machine{{Provider: "runpod", ID: "ci", Name: landing, Status: Running, Kind: "landing", CostPerHour: 0.6}}
	rows := JoinPool(machines, &Pool{Box: "a", Pods: []PoolPod{{Name: landing, CostPerHour: 0.6}, {Name: "acme-review-aaa"}}}, acmePods)
	if len(rows) != 1 || rows[0].Name != "acme-review-aaa" {
		t.Errorf("the landing pod shows once, as the CI machine's row, so the pool adds only the review pod: %+v", rows)
	}
}

func TestFailedProvidersComeFromTheReplyAndAreNoneWithoutTheField(t *testing.T) {
	b := startBroker(t)
	b.serve(t, `{"protocol":1,"box":"box-a","pods":[],"failed_providers":[{"provider":"vast","error":"401 bad key"}]}`)
	got, _ := Value[Pool](ReadSafely(PoolSource(b.deps(b.login))))
	if len(got.Failed) != 1 || got.Failed[0] != (FailedProvider{"vast", "401 bad key"}) {
		t.Errorf("failed providers: %+v", got.Failed)
	}
	*b.body = []byte(poolAnswer)
	if got, _ := Value[Pool](ReadSafely(PoolSource(b.deps(b.login)))); got.Failed != nil || len(got.Pods) != 2 {
		t.Errorf("an old pool's answer reads as before: %+v", got)
	}
}

// Claim: a login the broker refuses is said as that, and a broker that is out of reach is not.
func TestARefusedLoginIsToldFromABrokerOutOfReach(t *testing.T) {
	b := startBroker(t)
	wrong := func() (broker.Login, error) {
		l, err := b.login()
		l.Sign, _ = pooltest.NewLogin("monitor")
		return l, err
	}
	gone := func() (broker.Login, error) {
		l, err := b.login()
		l.URL = "nats://127.0.0.1:1"
		return l, err
	}
	for want, login := range map[string]func() (broker.Login, error){LoginRefused: wrong, "the pool's broker could not be reached": gone} {
		if r := ReadSafely(PoolSource(b.deps(login))); !r.CantTell || r.Why != want {
			t.Errorf("want %q, got %+v", want, r)
		}
	}
}
