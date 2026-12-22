package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/progresslog"
)

const demoKey = "progress/demo-1-sample/entries/1797178599972-STEP-1-executor-67c523.md"

// entry is a progress message as a sender writes it.
func entry(key, text string) string {
	data, _ := json.Marshal(progresslog.Entry{Key: key, Text: text})
	return string(data)
}

// Claims 1 and 2 (a report-only token publishes .progress): the relay stores only progress/<slug>/entries/<name>.md with a
// plan-name slug, a strict name, text of at most 16 KB, once; it answers ok only after the put, and a bucket that fails
// (the Head or the put) leaves nothing and answers a refusal.
func TestTheRelayStoresOnlyWellFormedEntriesOnceAndAnswersOkAfterThePut(t *testing.T) {
	e := newEnv(t)
	tok := e.token("dev", "pod-p", 0) // a report-only kind
	nc, _, err := e.jobConn(tok.Token, "pod-p")
	if err != nil {
		t.Fatal(err)
	}
	send := func(data string) reply {
		msg, err := nc.Request("cistore.job.pod-p.progress", []byte(data), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		var r reply
		json.Unmarshal(msg.Data, &r)
		return r
	}
	stored := "ci-logs/" + demoKey
	if r := send(entry(demoKey, "a clean note\n")); !r.OK || string(e.s3.objects[stored].data) != "a clean note\n" {
		t.Fatalf("a good entry: %+v", r)
	}
	for name, bad := range map[string]string{
		"not JSON":             "text",
		"another folder":       entry("ci-logs/dev/pod-p/x.md", "x"),
		"not under entries":    entry("progress/demo-1/other/a.md", "x"),
		"a slug in capitals":   entry("progress/Demo/entries/a.md", "x"),
		"an empty slug":        entry("progress//entries/a.md", "x"),
		"a dotted name":        entry("progress/demo-1/entries/../a.md", "x"),
		"a nested name":        entry("progress/demo-1/entries/a/b.md", "x"),
		"a name with a space":  entry("progress/demo-1/entries/a b.md", "x"),
		"not markdown":         entry("progress/demo-1/entries/a.txt", "x"),
		"an empty text":        entry("progress/demo-1/entries/a.md", ""),
		"text over 16 KB":      entry("progress/demo-1/entries/a.md", strings.Repeat("x", progresslog.TextMax+1)),
		"a message over 32 KB": `{"key":"progress/demo-1/entries/a.md","text":"x","pad":"` + strings.Repeat("x", progresslog.MsgMax) + `"}`,
	} {
		if r := send(bad); r.OK || r.Error == "" {
			t.Errorf("%s was taken: %+v", name, r)
		}
	}
	if r := send(entry(demoKey, strings.Repeat("y", progresslog.TextMax))); r.OK || string(e.s3.objects[stored].data) != "a clean note\n" {
		t.Errorf("an entry overwrote another: %+v", r)
	}
	if r := send(entry(demoKey, "a clean note\n")); !r.OK {
		t.Errorf("a retry of the same entry: %+v", r)
	}
	if e.s3.writes != 1 || len(e.s3.objects) != 1 {
		t.Fatalf("%d writes, objects %v", e.s3.writes, e.s3.objects)
	}
	other := "progress/demo-1-sample/entries/2-STEP-1-executor-aaaaaa.md"
	e.s3.failPut = true
	if r := send(entry(other, "z")); r.OK || e.s3.objects["ci-logs/"+other].data != nil {
		t.Errorf("ok before the put succeeded: %+v", r)
	}
	e.s3.failPut, e.s3.deny = false, true // a Head that fails for any reason but "not found" writes nothing
	if r := send(entry(other, "z")); r.OK {
		t.Errorf("a Head error was taken as absent: %+v", r)
	}
	if e.s3.writes != 1 {
		t.Errorf("%d writes", e.s3.writes)
	}
}

// Claim 2: a report-only token may publish its own .progress and nothing else new (not another job's, not an unlisted
// subject); the relay takes the job from the subject, so a serve restart (which empties its list of issued tokens) does not
// stop it; with [serve] progress unset it refuses and stores nothing.
func TestAReportOnlyTokenPublishesItsProgressAfterARestartAndNothingElseNew(t *testing.T) {
	e := newEnv(t)
	tok := e.token("dev", "pod-r", 0)
	nc, perms, err := e.jobConn(tok.Token, "pod-r")
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"cistore.job.pod-other.progress", "cistore.job.pod-r.progress.x", "cistore.job.pod-r.entries"} {
		nc.Publish(subject, []byte(entry(demoKey, "x")))
		nc.Flush()
		select {
		case err := <-perms:
			if !strings.Contains(strings.ToLower(err.Error()), "permissions violation") {
				t.Errorf("%s: %v", subject, err)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s was not refused", subject)
		}
	}
	e.stop()
	e.startServe() // a new serve: no issued tokens
	msg, err := nc.Request("cistore.job.pod-r.progress", []byte(entry(demoKey, "after a restart")), 5*time.Second)
	if err != nil || !strings.Contains(string(msg.Data), `"ok":true`) || string(e.s3.objects["ci-logs/"+demoKey].data) != "after a restart" {
		t.Fatalf("after a restart: %v %v", err, msg.Data)
	}
	e.stop()
	write(t, e.config, strings.Replace(readFile(t, e.config), "progress = true\n", "", 1))
	e.startServe()
	other := strings.Replace(demoKey, "1797", "1798", 1)
	msg, err = nc.Request("cistore.job.pod-r.progress", []byte(entry(other, "x")), 5*time.Second)
	if err != nil || strings.Contains(string(msg.Data), `"ok":true`) || e.s3.objects["ci-logs/"+other].data != nil {
		t.Fatalf("with progress unset: %v %v", err, msg)
	}
}

// Claims 1 and 2 at the command: `cistore progress FILE` sends through the session, or with --token-file straight to the
// broker (no session, no tailnet); a file that is no entry is refused before any connection (exit 3), as is the relay's
// refusal; no job file and no token file is a usage error.
func TestTheProgressCommandSendsThroughTheSessionOrDirectlyAndRefusesWithExit3(t *testing.T) {
	e := newEnv(t)
	tailnet := &countNet{}
	a, starts, _ := e.reporter("pod-c", tailnet)
	dir := shortDir(t)
	file := filepath.Join(dir, "e.json")
	write(t, file, entry(demoKey, "through the session"))
	if code := a.run([]string{"progress", file}); code != 0 || string(e.s3.objects["ci-logs/"+demoKey].data) != "through the session" {
		t.Fatalf("session send: %d %s", code, a.errs.(*syncBuffer))
	}
	// the same key again with other text: the relay refuses (exit 3), nothing changes
	write(t, file, entry(demoKey, "other"))
	if code := a.run([]string{"progress", file}); code != exitRefused || string(e.s3.objects["ci-logs/"+demoKey].data) != "through the session" {
		t.Errorf("a refusal by the relay: exit %d", code)
	}
	before := starts.Load()
	write(t, file, `{"key":"elsewhere/x.md","text":"x"}`)
	if code := a.run([]string{"progress", file}); code != exitRefused || starts.Load() != before {
		t.Errorf("a file that is no entry: exit %d", code)
	}
	a.run([]string{"end"})

	tok := e.token("dev", "pod-d", 0)
	jobFileData, _ := json.Marshal(jobFile{Token: tok.Token, Broker: e.srv.ClientURL()})
	tokenFile := filepath.Join(dir, "token.json")
	write(t, tokenFile, string(jobFileData))
	direct := strings.Replace(demoKey, "1797", "1799", 1)
	write(t, file, entry(direct, "direct"))
	d := &app{out: &syncBuffer{}, errs: &syncBuffer{}, home: dir}
	if code := d.run([]string{"progress", file, "--token-file", tokenFile}); code != 0 || string(e.s3.objects["ci-logs/"+direct].data) != "direct" {
		t.Errorf("direct send: %d %s", code, d.errs.(*syncBuffer))
	}
	if code := d.run([]string{"progress", file}); code != 2 {
		t.Errorf("no job and no token file: exit %d", code)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
