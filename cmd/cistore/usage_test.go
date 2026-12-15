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
	heads := 0
	e := newEnv(t)
	e.withRecords()
	nc := e.conn("dev", "acct-1")
	pod := e.conn("dev", "pod-f")
	report(t, pod, "pod-f", `{"v":1,"kind":"dev","every_s":60,"body":{}}`)
	report(t, pod, "pod-f", usageMsg("p", true))
	report(t, nc, "acct-1", `{"v":1,"kind":"usage","job":"acct-2","final":true,"models":{}}`)
	waitUntil(t, "the usage record", func() bool { return len(e.stored(usageFolder)) == 1 })
	e.s3.mu.Lock()
	e.s3.onHead = func() { heads++ }
	e.s3.mu.Unlock()
	report(t, nc, "acct-1", usageMsg("again", true))
	report(t, nc, "acct-1", usageMsg("again", true))
	e.passesDone(t)
	keys := e.stored(usageFolder)
	want := usageFolder + e.clock.Now().UTC().Format("2006-01") + "/acct-1.json"
	e.s3.mu.Lock()
	n := heads
	e.s3.mu.Unlock()
	// Each store of a usage is one HEAD: only the two passes' own sentinels asked, so acct-1 was not queued again.
	if len(keys) != 3 || !e.storedJob("acct-1") || e.s3.written() != 3 || n != 2 {
		t.Errorf("keys %v (%s once, and the two sentinels), %d HEADs after the repeats, want 2", keys, want, n)
	}
}

// passesDone is true once two usage passes that began after the call have finished: a sentinel job's usage is queued and
// stored twice in turn, and a pass takes the queue as it was when it began, so what was queued before has been dealt with.
func (e *env) passesDone(t *testing.T) {
	t.Helper()
	for _, job := range []string{"sentinel-1", "sentinel-2"} {
		report(t, e.conn("dev", job), job, usageMsg(job, true))
		waitUntil(t, job, func() bool { return e.storedJob(job) })
	}
}

func (e *env) storedJob(job string) bool {
	for _, k := range e.stored(usageFolder) {
		if strings.HasSuffix(k, "/"+job+".json") {
			return true
		}
	}
	return false
}

// Claim: a pod whose report goes stale before its usage does is still a pod's job when the usage goes stale: nothing is
// stored under usage/ (the record, if one comes while the usage is held, carries it).
func TestAPodsUsageIsNeverStoredAsAJobsWhenItsReportIsDroppedFirst(t *testing.T) {
	e := newEnv(t)
	e.withRecords()
	nc := e.conn("dev", "pod-s")
	report(t, nc, "pod-s", `{"v":1,"kind":"dev","every_s":60,"body":{}}`)
	e.clock.advance(6 * time.Hour)
	report(t, nc, "pod-s", usageMsg("s", false))
	e.clock.advance(7 * time.Hour) // the report is dropped, the usage is not
	e.reports()
	e.clock.advance(6 * time.Hour) // now the usage is too
	e.reports()
	e.passesDone(t)
	if e.storedJob("pod-s") {
		t.Errorf("a pod's usage was stored as a job's: %v", e.stored(usageFolder))
	}
}

// Claim: "final" is read on any kind of report: a non-pod job's account report that says final stores the usage it last sent.
func TestFinalOnAnotherKindOfReportStoresTheJobsLastUsage(t *testing.T) {
	e := newEnv(t)
	e.withRecords()
	nc := e.conn("dev", "acct-6")
	report(t, nc, "acct-6", usageMsg("held", false))
	if n := len(e.stored(usageFolder)); n != 0 {
		t.Fatalf("stored before the job ended: %d", n)
	}
	report(t, nc, "acct-6", `{"v":1,"kind":"account","final":true,"every_s":60,"body":{}}`)
	waitUntil(t, "the usage record", func() bool { return e.storedJob("acct-6") })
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
