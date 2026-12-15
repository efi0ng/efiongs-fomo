package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

const usageFolder = "ci-logs/usage/"

func (e *env) conn(kind, job string) *nats.Conn {
	e.t.Helper()
	tok := e.token(kind, job, 0)
	nc, _, err := e.jobConn(tok.Token, job)
	if err != nil {
		e.t.Fatal(err)
	}
	return nc
}

func (e *env) stored(prefix string) (keys []string) {
	e.s3.mu.Lock()
	defer e.s3.mu.Unlock()
	for k := range e.s3.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys
}

func usageMsg(tag string, final bool) string {
	f := ""
	if final {
		f = `"final":true,`
	}
	return `{"v":1,"kind":"usage",` + f + `"tag":"` + tag + `","models":{}}`
}

// Claim: a usage message never replaces the job's last report and reports does not list it; the pod's record holds both,
// each the last of its kind, and its Why still comes from the report.
func TestPodRecordHoldsLastReportAndLastUsage(t *testing.T) {
	e := newEnv(t)
	dir := e.withRecords()
	nc := e.conn("dev", "pod-u")
	devReport := `{"v":1,"kind":"dev","every_s":60,"body":{"removing":true}}`
	report(t, nc, "pod-u", usageMsg("old", false))
	report(t, nc, "pod-u", devReport)
	report(t, nc, "pod-u", usageMsg("new", false))
	if r := e.reports()["pod-u"]; r.Kind != "dev" || string(r.Report) != devReport || len(e.reports()) != 1 {
		t.Errorf("reports changed by a usage message: %+v", r)
	}
	file, key := dropRecord(t, dir, "pod-u", pool.WhyGone)
	waitUntil(t, "the record", gone(file))
	e.s3.mu.Lock()
	got := e.s3.objects[key].data
	e.s3.mu.Unlock()
	var r pool.Record
	if err := json.Unmarshal(got, &r); err != nil || r.Why != pool.WhyIdle || string(r.Report) != devReport || string(r.Usage) != usageMsg("new", false) {
		t.Errorf("record %s (%v)", got, err)
	}
	if n := len(e.stored(usageFolder)); n != 0 {
		t.Errorf("a pod's job also left %d usage records", n)
	}
}

// Claim: a non-pod job's usage is stored once at its final report, however many it sends, under the job in the subject
// and never one the body names, and a pod's final report stores none.
func TestFinalStoresUsageOnceUnderTheSubjectsJob(t *testing.T) {
	e := newEnv(t)
	e.withRecords()
	nc := e.conn("dev", "acct-1")
	pod := e.conn("dev", "pod-f")
	report(t, pod, "pod-f", `{"v":1,"kind":"dev","every_s":60,"body":{}}`)
	report(t, pod, "pod-f", usageMsg("p", true))
	report(t, nc, "acct-1", `{"v":1,"kind":"usage","job":"acct-2","final":true,"models":{}}`)
	waitUntil(t, "the usage record", func() bool { return len(e.stored(usageFolder)) == 1 })
	report(t, nc, "acct-1", usageMsg("again", true))
	report(t, nc, "acct-1", usageMsg("again", true))
	time.Sleep(200 * time.Millisecond) // ten records passes
	keys := e.stored(usageFolder)
	want := usageFolder + e.clock.Now().UTC().Format("2006-01") + "/acct-1.json"
	if len(keys) != 1 || keys[0] != want || e.s3.written() != 1 {
		t.Errorf("keys %v, writes %d, want only %s", keys, e.s3.written(), want)
	}
}

// Claim: a usage whose put fails stays queued and is stored on the next round.
func TestFailedUsagePutIsStoredNextRound(t *testing.T) {
	e := newEnv(t)
	e.withRecords()
	e.s3.mu.Lock()
	e.s3.deny = true
	e.s3.mu.Unlock()
	nc := e.conn("dev", "acct-3")
	report(t, nc, "acct-3", usageMsg("x", true))
	waitUntil(t, "the failure", func() bool { return strings.Contains(e.errs.String(), "usage is kept for the next try") })
	if e.s3.written() != 0 {
		t.Fatal("written while down")
	}
	e.s3.mu.Lock()
	e.s3.deny = false
	e.s3.mu.Unlock()
	waitUntil(t, "the usage record", func() bool { return len(e.stored(usageFolder)) == 1 })
}

// Claim: a silent non-pod job's usage is stored when its reports are dropped.
func TestSilentJobUsageIsStoredWhenReportsAreDropped(t *testing.T) {
	e := newEnv(t)
	e.withRecords()
	nc := e.conn("dev", "acct-4")
	report(t, nc, "acct-4", usageMsg("y", false))
	report(t, nc, "acct-4", `{"v":1,"kind":"account","every_s":60,"body":{}}`)
	if n := len(e.stored(usageFolder)); n != 0 {
		t.Fatalf("stored before the job ended: %d", n)
	}
	e.clock.advance(reportLife + time.Minute)
	e.reports() // any request prunes
	waitUntil(t, "the usage record", func() bool { return len(e.stored(usageFolder)) == 1 })
}

// Claim: with no records folder, nothing is stored and serve says so once.
func TestUsageWithoutRecordsFolderIsNotStored(t *testing.T) {
	e := newEnv(t)
	nc := e.conn("dev", "acct-5")
	report(t, nc, "acct-5", usageMsg("z", true))
	report(t, nc, "acct-5", usageMsg("z", true))
	if n := strings.Count(e.errs.String(), "no records folder is set"); n != 1 || e.s3.written() != 0 {
		t.Errorf("logged %d times, %d writes", n, e.s3.written())
	}
}
