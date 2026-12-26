package sources

import (
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
)

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// pgrepCall is the one command the box is asked to find a test job.
const pgrepCall = "pgrep -af '" + landJobProcess + "'"

func TestTheDropletsThreeReadsAreSeparateSSHCallsEachWithATimeLimitAndNoWritingCommand(t *testing.T) {
	expected := formats.Load(t)
	at := expected.NowTime(t)
	f := &fakeBox{answers: map[string][2]string{
		"status --json": {"0", tailnetAnswer}, pgrepCall: {"0", ""},
		"cat /srv/ci/landing.json": {"0", formats.Sample(t, "landing-testing.json")},
		toolsCall:                  {"0", formats.Sample(t, "tools-failed.json")},
	}}
	box := f.box()
	merge, err := ReadDropletMerge(box, at, &MergeWatch{})
	if err != nil {
		t.Fatal(err)
	}
	if !merge.Up || !merge.Merging || merge.PullRequest == nil || merge.Step != expected.StepWords["landing-testing.json"] {
		t.Errorf("merge %+v", merge)
	}
	tools, err := ReadDropletTools(box)
	if err != nil || !tools.Up || tools.Record == nil || tools.Record.Failure == nil || tools.Record.Failure.Commit != "3f2a9c1d4e5b60718293a4b5c6d7e8f901234567" || tools.Record.Commit != "aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44" {
		t.Errorf("tools %+v %v", tools, err)
	}
	if len(f.calls) != 5 || strings.Count(strings.Join(f.calls, "\n"), "ssh root@100.64.0.5") != 3 {
		t.Fatalf("one tailnet call for each question and three separate ssh calls: %q", f.calls)
	}
	for i, call := range f.calls {
		if f.limits[i] <= 0 || f.limits[i] > time.Minute {
			t.Errorf("%q has no sensible time limit: %v", call, f.limits[i])
		}
		for _, writer := range []string{" rm ", " touch ", " > ", " tee ", "logout", " mv "} {
			if strings.Contains(call, writer) {
				t.Errorf("%q writes on the box", call)
			}
		}
	}
	// A box that is idle is not asked for its landing note; one that does not answer is not guessed at.
	f.answers[pgrepCall] = [2]string{"1", ""}
	f.calls = nil
	idle, err := ReadDropletMerge(box, at, &MergeWatch{})
	if err != nil || !idle.Up || idle.Merging || idle.Step != "" || strings.Contains(strings.Join(f.calls, "|"), "landing.json") {
		t.Errorf("idle: %+v %v %q", idle, err, f.calls)
	}
	f.answers[pgrepCall] = [2]string{"2", "ssh: connect timed out"}
	if r := ReadSafely(DropletMergeSource(box, func() time.Time { return at })); !r.CantTell || r.Why != "the Droplet didn't answer" {
		t.Errorf("ssh failing: %+v", r)
	}
	f.answers["status --json"] = [2]string{"0", `{"Peer": {}}`}
	if off, err := ReadDropletMerge(box, at, &MergeWatch{}); err != nil || off.Up {
		t.Errorf("not on the tailnet: %+v %v", off, err)
	}
}

// Claim: a failed ssh call is not known, never another file's record: each note is its own call, so no second one can fall back.
func TestAFailedSSHCallReadsToolsAsNotKnown(t *testing.T) {
	f := &fakeBox{answers: map[string][2]string{"status --json": {"0", tailnetAnswer}, toolsCall: {"2", "ssh: connect timed out"}}}
	tools, err := ReadDropletTools(f.box())
	if err != nil || !tools.Up || tools.Record != nil {
		t.Errorf("a failed call is not known: %+v %v", tools, err)
	}
	if n := strings.Count(strings.Join(f.calls, "\n"), "ssh root@"); n != 1 {
		t.Errorf("one call reads tools.json, got %d: %q", n, f.calls)
	}
}

func TestEveryToolsJSONSampleReadsAsItsHandWrittenRecord(t *testing.T) {
	const old, tip = "aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44", "3f2a9c1d4e5b60718293a4b5c6d7e8f901234567"
	want := map[string][3]string{ // commit, updating to, failed commit
		"tools-tip.json": {tip, "", ""}, "tools-updating.json": {old, tip, ""}, "tools-failed.json": {old, "", tip},
	}
	for name := range formats.Load(t).ToolsWords {
		r := ParseToolsRecord([]byte(formats.Sample(t, name)))
		if r == nil {
			t.Fatalf("%s is not read", name)
		}
		failed := ""
		if r.Failure != nil {
			failed = r.Failure.Commit
		}
		if got := [3]string{r.Commit, text(r.UpdatingTo), failed}; got != want[name] {
			t.Errorf("%s reads %v, want %v", name, got, want[name])
		}
	}
	if ParseToolsRecord([]byte("[1]")) != nil || ParseToolsRecord([]byte("null")) != nil {
		t.Error("what is not a record is not read")
	}
}

func TestTheDropletIsReadFromDigitalOceanAndAFailureNeverCarriesTheKey(t *testing.T) {
	const api = "GET https://api.digitalocean.com/v2"
	sizes := okReply(`{"sizes": [{"slug": "s-2vcpu-4gb", "price_hourly": 0.03571}, {"slug": "s-1vcpu-1gb", "price_hourly": 0.00893}]}`)
	h := &fakeHTTP{routes: map[string]recorded{
		api + "/droplets?tag_name=acme-ci&per_page=50": okReply(`{"droplets": [{"size_slug": "s-2vcpu-4gb", "created_at": "2026-12-04T09:00:00Z", "region": {"slug": "fra1"}}]}`),
		api + "/sizes?per_page=200":                    sizes,
	}}
	secrets := secretsOf(map[string]string{keyDigitalOcean: "do-secret-token"})
	open := DigitalOceanFrom(secrets, h.client())
	at := time.Date(2026, 12, 4, 10, 8, 0, 0, time.UTC)
	do, err := open()
	if err != nil {
		t.Fatal(err)
	}
	d, err := ReadDroplet(do, "acme-ci", at)
	if err != nil || !d.Up || d.UpSeconds != 4080 || d.Place != "s-2vcpu-4gb · fra1" || d.CostPerHour != 0.03571 || d.CostSoFar == nil || *d.CostSoFar != 4080.0/3600*0.03571 {
		t.Errorf("up: %+v %v", d, err)
	}
	if got := h.seen[0].Header.Get("Authorization"); got != "Bearer do-secret-token" {
		t.Errorf("the key goes in the header: %q", got)
	}
	// A Droplet powered off is still there, and billed; only a product box keeps its state when the price cannot be read.
	h.routes[api+"/droplets?tag_name=acme-ci&per_page=50"] = okReply(`{"droplets": [{"status": "off", "size_slug": "s-9", "created_at": "2026-12-04T09:00:00Z", "region": {"slug": "fra1"}}]}`)
	product := ReadSafely(ProductDropletSource(open, "acme-ci", func() time.Time { return at }))
	if got, ok := product.Value.(Droplet); !ok || !got.Up || got.Running() || !got.PriceUnknown || got.CostSoFar != nil || got.Place != "s-9 · fra1" {
		t.Errorf("off, its size not priced: %+v", product)
	}
	if central := ReadSafely(DropletSource(open, "acme-ci", func() time.Time { return at })); !central.CantTell {
		t.Errorf("the central Droplet without a price: %+v", central)
	}
	h.routes[api+"/droplets?tag_name=acme-ci&per_page=50"] = okReply(`{"droplets": []}`)
	if d, err = ReadDroplet(do, "acme-ci", at); err != nil || d.Up || d.CostPerHour != 0.00893 {
		t.Errorf("down: what starting it would cost an hour: %+v %v", d, err)
	}
	h.routes[api+"/sizes?per_page=200"] = recorded{status: 500, body: "do-secret-token"}
	r := ReadSafely(DropletSource(open, "acme-ci", func() time.Time { return at }))
	if !r.CantTell || r.Why != "DigitalOcean refused the question (500)" || strings.Contains(r.Why+r.Detail, "do-secret-token") {
		t.Errorf("a failure: %+v", r)
	}
	if r = ReadSafely(DropletSource(DigitalOceanFrom(secretsOf(nil), h.client()), "acme-ci", func() time.Time { return at })); r.Why != "DIGITAL_OCEAN_ADMIN_API_KEY is not set" {
		t.Errorf("no key: %+v", r)
	}
}

func TestALandingIsAPullRequestTestAndASuiteOrPodCommandIsNotWhateverIsAlsoRunningAndWhatCannotBeReadIsNeverIdle(t *testing.T) {
	const (
		newTest  = "5001 /usr/local/bin/landing test --dir /srv/ci --target main --pool-config /srv/ci/.config/acme-ci/pod-pool.toml"
		newSuite = "5002 /usr/local/bin/landing suite --dir /srv/ci --target main"
		newPod   = "5003 /usr/local/bin/landing pod /srv/ci/pr-test-work/spec.json"
	)
	for _, c := range []struct {
		name           string
		code           int
		out            string
		running, known bool
	}{
		{"new test", 0, newTest, true, true},
		{"new test with its pod", 0, newTest + "\n" + newPod, true, true},
		{"new suite", 0, newSuite, false, true},
		{"new suite with its pod", 0, newSuite + "\n" + newPod, false, true},
		{"a pod command alone", 0, newPod, false, true},
		{"unreadable match", 0, "", true, true},
		{"landing with no command", 0, "5004 /usr/local/bin/landing", true, true},
		{"no match", 1, "", false, true},
		{"ssh failed", 255, "ssh: connect failed", false, false},
	} {
		if running, known := landingFromPgrep(c.code, c.out); running != c.running || known != c.known {
			t.Errorf("%s: running %v known %v, want %v %v", c.name, running, known, c.running, c.known)
		}
	}
}

func TestTheMergeWatchKeepsTheLastRunSeenToEnd(t *testing.T) {
	watch := &MergeWatch{}
	record := func(started string) landingstage.Record {
		rec, _ := landingstage.Decode([]byte(`{"pr": 42, "started": "` + started + `"}`))
		return rec
	}
	if watch.Observe(false, nil, now) != nil {
		t.Fatal("an idle runner never seen busy has no last run")
	}
	watch.Observe(true, record("2026-12-04T10:00:00+00:00"), now)
	last := watch.Observe(false, nil, now.Add(time.Minute))
	if last == nil || last.Number != 42 || !last.StartedAt.Equal(now.Add(-8*time.Minute)) || !last.IdleAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("last run %+v", last)
	}
	watch.Observe(true, record("2026-12-05T00:00:00+00:00"), now) // a start in the future is taken as now
	if last = watch.Observe(false, nil, now.Add(2*time.Minute)); !last.StartedAt.Equal(now) {
		t.Errorf("a future start was kept: %+v", last)
	}
}
