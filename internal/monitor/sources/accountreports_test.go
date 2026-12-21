package sources

import (
	"errors"
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type accountWorld struct {
	creds, state string
	clock        time.Time
	reply        string
	err          error
}

// newAccountWorld is a Monitor with a feed record (or none) and a state folder; its reply is what the broker lists.
func newAccountWorld(t *testing.T, record bool) *accountWorld {
	t.Helper()
	w := &accountWorld{creds: t.TempDir(), state: t.TempDir(), clock: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), reply: `{"ok":true,"reports":[]}`}
	if record {
		writeFeedRecord(t, w.creds, "fomo-factory")
	}
	return w
}

// writeFeedRecord writes a local feed record under name, as the Factory's login names the account's: `dev_pod_feed-<target>.json`, the target
// being the account (`tools/factory_account/target.py`, ACCOUNT).
func writeFeedRecord(t *testing.T, dir, name string) {
	t.Helper()
	text := `{"name":"` + name + `","address":"localhost","port":22,"user":"fomo-factory","harness":"pi","key_file":"/k/ssh_key","receiver":"r","local":true}`
	if err := os.WriteFile(filepath.Join(dir, "dev_pod_feed-"+name+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// source is a Monitor that has just started: it keeps nothing in memory, only the state folder.
func (w *accountWorld) source() Source {
	a := &accountSource{ask: func() ([]byte, error) { return []byte(w.reply), w.err }, credentials: w.creds, now: func() time.Time { return w.clock },
		file: filepath.Join(w.state, accountStateFile)}
	return Named{N: "account", L: "fomo-factory account", Do: a.read}
}

func (w *accountWorld) read(t *testing.T, s Source) Account {
	t.Helper()
	r := ReadSafely(s)
	if !r.OK() {
		t.Fatalf("the account could not be read: %+v", r)
	}
	return r.Value.(Account)
}

func (w *accountWorld) epoch(ago time.Duration) float64 { return float64(w.clock.Add(-ago).Unix()) }

// wire is a session as the reporter sends it: plan use of provider on the clock's day, last message ago before the clock.
func (w *accountWorld) wire(id string, plan bool, usd float64, ago time.Duration) string {
	day := w.clock.Format("2006-01-02")
	entry := fmt.Sprintf(`{"usd":%v,"unpriced":false,"plan":%v}`, usd, plan)
	return fmt.Sprintf(`{"harness":"claude","id":%q,"folder":%q,"first":%v,"last":%v,"providers":{"anthropic":%s},"days":{%q:{"anthropic":%s}}}`,
		id, "/home/fomo-factory/work/acme", w.epoch(ago+time.Hour), w.epoch(ago), entry, day, entry)
}

// report is a reporter's report as the broker lists it, received receivedS seconds before the world's clock: the reporter read the
// account at that moment (account.now).
func report(job string, receivedS int, state string, partial bool, sessions ...string) string {
	return reportOfKind("account", job, receivedS, state, partial, sessions...)
}

// reportOfKind is report with the kind the reporter gave it: `account`, or `dev` from a reporter started before .
func reportOfKind(kind, job string, receivedS int, state string, partial bool, sessions ...string) string {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC).Unix() - int64(receivedS)
	return fmt.Sprintf(`{"job":%q,"kind":%q,"received_s":%d,"report":{"v":1,"kind":%q,"every_s":60,"body":{"state":%q,"idle_s":0,"account":{"now":%d,"partial":%v,"sessions":[%s]}}}}`,
		job, kind, receivedS, kind, state, now, partial, strings.Join(sessions, ","))
}

// Claim: a session started before the reporter's kind became `account` still sends `dev`, and its report is the account's while it
// is the newest; a `factory-` report of any other kind is not the account's.
func TestAnAccountReportOfTheOldKindStillCountsAndAnotherKindDoesNot(t *testing.T) {
	w := newAccountWorld(t, true)
	w.reply = replyOf(reportOfKind("dev", "factory-old-1", 30, "working", false, w.wire("s1", true, 3, time.Minute)),
		reportOfKind("other", "factory-new-2", 10, "working", false, w.wire("s1", true, 9, time.Minute)))
	got := w.read(t, w.source())
	if ids(got) != "s1" || got.Sessions[0].Providers["anthropic"].USD != 3 {
		t.Fatalf("the dev report is the account's, the other kind is not: %+v", got)
	}
}

func replyOf(reports ...string) string {
	return `{"ok":true,"reports":[` + strings.Join(reports, ",") + `]}`
}

func ids(a Account) string {
	var out []string
	for _, s := range a.Sessions {
		out = append(out, s.ID)
	}
	return strings.Join(out, ",")
}

// Claim: the Factory's reporter output (the fixture) is read: its three sessions are the account's, and they come back from the
// state file with no report at all (a Monitor or broker that restarted).
func TestTheReportersFixtureIsTheAccountAndSurvivesARestartWithNoReport(t *testing.T) {
	data := formats.Sample(t, "account-report.json")
	w := newAccountWorld(t, true)
	w.clock = time.Unix(1796126500, 0).UTC()
	w.reply = replyOf(`{"job":"factory-plan-ab12","kind":"account","received_s":5,"report":` + data + `}`)
	got := w.read(t, w.source())
	if ids(got) != "c1,top,pi1" || !got.Known || got.Partial || !got.Sessions[0].Read || got.Sessions[0].Providers["anthropic"].USD != 40 {
		t.Fatalf("the fixture's sessions, newest first: %+v", got)
	}
	w.reply = replyOf() // the broker came back empty
	if again := w.read(t, w.source()); ids(again) != "c1,top,pi1" || again.Partial || again.Sessions[1].Days["2026-12-01"]["openai"].USD != 0.25 {
		t.Errorf("a restart keeps the state file's sessions and figures: %+v", again)
	}
}

// Claim: the newest report that carries an account is the account's state, however many `factory-` jobs report it; a report with no account
// object, a pod's report and an unreadable one leave it as it was; a session a newer report leaves out (its size limit) keeps its last
// figures, and a session in both takes the newest figures. No feed record is no account.
func TestTheNewestAccountReportReplacesFiguresAndNothingElseDropsASession(t *testing.T) {
	w := newAccountWorld(t, true)
	w.reply = replyOf(report("factory-a-1", 90, "idle", false, w.wire("s1", true, 1, time.Hour), w.wire("s2", true, 2, time.Hour)))
	w.read(t, w.source())
	noAccount := `{"job":"factory-b-2","kind":"dev","received_s":1,"report":{"v":1,"kind":"dev","body":{"state":"working","idle_s":0}}}`
	podReport := report("acme-dev-9", 1, "working", false, w.wire("pod", true, 9, 0)) // not a factory job
	w.reply = replyOf(
		report("factory-a-1", 100, "idle", false, w.wire("s1", true, 1, time.Hour), w.wire("s2", true, 2, time.Hour)), // older: ignored
		report("factory-c-3", 30, "working", false, w.wire("s1", true, 5, time.Minute)),                               // newest with an account
		noAccount, podReport, `{"job":"factory-d-4","kind":"dev","received_s":2,"report":"not an object"}`)
	got := w.read(t, w.source())
	if ids(got) != "s1,s2" {
		t.Fatalf("s2 is not in the newest report and stays; the pod's session never joins: %q", ids(got))
	}
	if got.Sessions[0].Providers["anthropic"].USD != 5 || got.Sessions[1].Providers["anthropic"].USD != 2 {
		t.Errorf("the newest report's figures replace, the absent one keeps its last: %+v", got.Sessions)
	}
	w.reply = replyOf(noAccount)
	if kept := w.read(t, w.source()); ids(kept) != "s1,s2" || kept.Sessions[0].Providers["anthropic"].USD != 5 {
		t.Errorf("a report with no account leaves the state unchanged: %+v", kept)
	}
	if r := ReadSafely(newAccountWorld(t, false).source()); !r.Absent {
		t.Errorf("no feed record, no account: %+v", r)
	}
}

// Claim: the account is known by the record the Factory writes, `dev_pod_feed-fomo-factory.json`; the earlier tooling's
// `fomo-factory-pi` record, which login removes, is no account.
func TestTheAccountIsKnownByTheFactorysRecord(t *testing.T) {
	w := newAccountWorld(t, false)
	writeFeedRecord(t, w.creds, "fomo-factory-pi")
	if r := ReadSafely(w.source()); !r.Absent {
		t.Errorf("only the old record, no account: %+v", r)
	}
	writeFeedRecord(t, w.creds, "fomo-factory")
	w.reply = replyOf(report("factory-a-1", 5, "idle", false, w.wire("s1", true, 1, time.Hour)))
	if got := w.read(t, w.source()); ids(got) != "s1" {
		t.Errorf("with the Factory's record the account's sessions are listed: %+v", got)
	}
}

// Claim: a session whose last message is over 30 days old leaves the state file.
func TestASessionOver30DaysOldLeaves(t *testing.T) {
	w := newAccountWorld(t, true)
	w.reply = replyOf(report("factory-a-1", 5, "idle", false, w.wire("old", true, 1, 31*24*time.Hour), w.wire("new", true, 1, 29*24*time.Hour)))
	if got := w.read(t, w.source()); ids(got) != "new" {
		t.Errorf("only the session of 29 days ago stays: %q", ids(got))
	}
	w.reply = replyOf()
	if got := w.read(t, w.source()); ids(got) != "new" {
		t.Errorf("and the file lost the old one: %q", ids(got))
	}
}

// Claim: a working report not heard from for over 3 minutes is partial only when today's use can bill money; an idle report never is; a
// report that says it is partial makes the account partial; a stale report from before today is not today's partial.
func TestAStaleWorkingReportIsPartialOnlyWhenMoneyIsPossibleAndAnIdleOneNeverIs(t *testing.T) {
	cases := []struct {
		name      string
		plan      bool
		state     string
		receivedS int
		says      bool
		partial   bool
	}{
		{"working, stale, money", false, "working", 200, false, true},
		{"working, stale, plan use only", true, "working", 200, false, false},
		{"working, fresh, money", false, "working", 150, false, false},
		{"idle at exit, money", false, "idle", 40000, false, false},
		{"working, stale since yesterday, money", false, "working", 11 * 3600, false, false},
		{"it says partial", true, "idle", 5, true, true},
	}
	for _, c := range cases {
		w := newAccountWorld(t, true)
		w.reply = replyOf(report("factory-a-1", c.receivedS, c.state, c.says, w.wire("s1", c.plan, 2, time.Minute)))
		if got := w.read(t, w.source()); got.Partial != c.partial || !got.Known {
			t.Errorf("%s: partial %v, want %v", c.name, got.Partial, c.partial)
		}
	}
}

// Claim: a state file that cannot be read is partial (never $0 and never silently empty) until the next report rebuilds it; no report and
// no file is nothing counted, not partial; a broker that cannot be asked still returns what is kept.
func TestAnUnreadableStateFileIsPartialUntilAReportRebuildsItAndNoStateIsNotPartial(t *testing.T) {
	w := newAccountWorld(t, true)
	if got := w.read(t, w.source()); got.Known || got.Partial || len(got.Sessions) != 0 {
		t.Errorf("between sessions, with nothing kept: %+v", got)
	}
	file := filepath.Join(w.state, accountStateFile)
	if err := os.WriteFile(file, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := w.read(t, w.source()); !got.Partial || !got.Known {
		t.Errorf("an unreadable file is partial: %+v", got)
	}
	w.reply = replyOf(report("factory-a-1", 5, "idle", false, w.wire("s1", true, 1, time.Hour)))
	if got := w.read(t, w.source()); got.Partial || ids(got) != "s1" {
		t.Errorf("the next report rebuilds it: %+v", got)
	}
	if again := w.read(t, w.source()); ids(again) != "s1" || again.Partial {
		t.Errorf("and the file reads again: %+v", again)
	}
	w.err = errors.New("no broker")
	if r := ReadSafely(w.source()); !r.CantTell || ids(r.Kept.(Account)) != "s1" {
		t.Errorf("a broker that cannot be asked can't tell, and keeps what the file has: %+v", r)
	}
}

// Claim: an older report left in the broker (by account.now, whatever its reception) never replaces newer saved figures; a state file that
// could not be written is written again by the next reading, even when the report is the same; and a day's truncation is kept in the
// state file, but is partial on that day only.
func TestOlderReportsNeverRollBackAndAFailedWriteIsRetriedAndTruncationIsOfItsDay(t *testing.T) {
	w := newAccountWorld(t, true)
	file := filepath.Join(w.state, accountStateFile)
	if err := os.Mkdir(file, 0o700); err != nil { // a write cannot replace a folder
		t.Fatal(err)
	}
	w.reply = replyOf(report("factory-a-1", 30, "idle", true, w.wire("s1", true, 5, time.Hour)))
	s := w.source()
	if r := ReadSafely(s); !r.CantTell {
		t.Fatalf("the write fails: %+v", r)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	w.read(t, s) // the same report, now written
	w.reply = replyOf(report("factory-b-2", 100, "idle", false, w.wire("s1", true, 2, time.Hour)))
	if got := w.read(t, w.source()); got.Sessions[0].Providers["anthropic"].USD != 5 || !got.Partial {
		t.Errorf("an older report is not applied, and the saved truncation of today stays: %+v", got)
	}
	w.reply = replyOf()
	w.clock = w.clock.Add(15 * time.Hour) // the next UTC day, the broker empty
	if got := w.read(t, w.source()); ids(got) != "s1" || got.Partial {
		t.Errorf("yesterday's truncation does not make today partial: %+v", got)
	}
}
