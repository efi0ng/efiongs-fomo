package check

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
)

func setOut(summary, key string) string { return found(summary, key, "Gone: "+key, "Details of "+key) }

// An answer from the command: nothing found is ok, a finding is gone and files one issue whose text ends with the line
// that finds it again; the same set found again files nothing; another set files another.
func TestAFindingFilesOneIssueForEachNewSetAndNothingForTheSameSetAgain(t *testing.T) {
	w := newWorld(t)
	w.day(1, found("0 gone", "", "", ""), 0)
	if r := w.last(); r["result"] != "ok" || r["ref"] != nil || len(w.tracker.created) != 0 {
		t.Fatalf("nothing found: %v, %d issues", r, len(w.tracker.created))
	}
	line := w.day(2, setOut("1 gone", "a"), 0)
	r := w.last()
	if r["result"] != "gone" || r["ref"] != "ACME-10" || len(w.tracker.created) != 1 || !strings.Contains(line, "watch: 1 gone; filed ACME-10") {
		t.Fatalf("a set found: %v %q %v", r, line, w.tracker.created)
	}
	if issue := w.tracker.created[0]; issue.Title != "Gone: a" || !strings.HasSuffix(issue.Text, "Details of a\n\nCheck: `watch`\nSet: `a`") {
		t.Errorf("the issue: %+v", issue)
	}
	w.day(3, setOut("1 gone", "a"), 0)
	if r := w.last(); r["result"] != "gone" || r["ref"] != nil || len(w.tracker.created) != 1 {
		t.Errorf("the same set again: %v, %d issues", r, len(w.tracker.created))
	}
	w.day(4, setOut("1 gone", "b"), 0)
	if r := w.last(); r["ref"] != "ACME-11" || len(w.tracker.created) != 2 {
		t.Errorf("another set: %v, %d issues", r, len(w.tracker.created))
	}
}

// A set that cleared is forgotten, so the same one found later is new.
func TestAClearedSetIsForgotten(t *testing.T) {
	w := newWorld(t)
	w.day(1, setOut("1 gone", "a"), 0)
	w.day(2, found("0 gone", "", "", ""), 0)
	if w.state().Filed != "" {
		t.Errorf("the state after a clear day: %+v", w.state())
	}
	w.tracker.open = nil // the issue was closed meanwhile
	w.day(3, setOut("1 gone", "a"), 0)
	if len(w.tracker.created) != 2 {
		t.Errorf("the set found again after a clear day filed %d issues in all", len(w.tracker.created))
	}
}

// Claim 1: a failed check, by any of its ways, files nothing and keeps the set filed last, so the set found after it is
// not filed again.
func TestAFailedCheckFilesNothingAndKeepsTheSetFiledLast(t *testing.T) {
	w := newWorld(t)
	w.day(1, setOut("1 gone", "a"), 0)
	for n, c := range []struct {
		out  string
		exit int
	}{{found("x", "", "", ""), 1}, {"not json", 0}, {`{"summary":"x","oops":1}`, 0}, {setOut("1 gone", "zzz") + "\n" + setOut("1 gone", "zzz"), 0}, {"", 0}} {
		w.day(2+n, c.out, c.exit)
		if r := w.last(); r["result"] != "failed" || len(w.tracker.created) != 1 || w.state().Filed != "a" {
			t.Fatalf("%q exit %d: %v, %d issues, state %+v", c.out, c.exit, r, len(w.tracker.created), w.state())
		}
	}
	w.day(8, setOut("1 gone", "a"), 0)
	if len(w.tracker.created) != 1 || w.last()["result"] != "gone" {
		t.Errorf("the set filed before the failures was filed again: %v", w.tracker.created)
	}
}

// Claim 2: an open issue is found only by its whole Set: line, so the issue for {a b} is not the one for {a}, and an
// issue open for the set is not filed again even when the state does not know it.
func TestAnOpenIssueIsFoundOnlyByItsWholeSetLine(t *testing.T) {
	w := newWorld(t)
	w.tracker.open = []suite.Issue{{Identifier: "ACME-3", Title: "Gone: a b", Text: "Gone: a b\nSet: `a b`\nand the word Set: `a` in a sentence"},
		{Identifier: "ACME-4", Title: "Gone: c", Text: "Gone: c\n  Set: `c`  \r\n"}}
	w.day(1, setOut("1 gone", "a"), 0)
	if r := w.last(); r["ref"] != "ACME-10" || len(w.tracker.created) != 1 {
		t.Fatalf("a new set taken for an old one: %v, %v", r, w.tracker.created)
	}
	w.day(2, setOut("1 gone", "c"), 0)
	if r := w.last(); r["ref"] != "ACME-4" || len(w.tracker.created) != 1 {
		t.Errorf("a set with an open issue was filed again: %v, %v", r, w.tracker.created)
	}
}

// Claim 3: a filing that fails keeps the set and text it was first given, tries again on each pass with them (the check
// is not run again), and a Linear that is down is the day's failure, not the set's loss.
func TestAFilingThatFailsIsTriedAgainWithTheSetItWasFirstGiven(t *testing.T) {
	w := newWorld(t)
	w.tracker.down = errors.New("Linear is down")
	line := w.day(1, found("1 gone", "a", "Gone: a", "the first text"), 0)
	if r := w.last(); r["result"] != "failed" || !strings.Contains(line, "Linear is down") || w.state().Pending == nil || w.state().Filed != "" {
		t.Fatalf("while Linear is down: %v %q %+v", r, line, w.state())
	}
	if again, _ := w.sched.Tick(t.Context()); !strings.Contains(again, "filing retried") || !strings.Contains(again, "Linear is down") || w.state().Pending == nil {
		t.Errorf("a pass while it is still down: %q", again)
	}
	w.tracker.down = nil
	w.day(1, found("2 gone", "b", "Gone: b", "a different text"), 0) // the same day: no new check, only the retry
	if len(w.tracker.created) != 1 || w.tracker.created[0].Title != "Gone: a" || !strings.Contains(w.tracker.created[0].Text, "the first text") ||
		w.state().Filed != "a" || w.state().Pending != nil {
		t.Fatalf("the retry: %v, %+v", w.tracker.created, w.state())
	}
	w.day(2, found("1 gone", "a", "Gone: a", "the first text"), 0)
	if len(w.tracker.created) != 1 {
		t.Errorf("the set filed by the retry was filed again: %v", w.tracker.created)
	}
}

// While a set waits to be filed no new check starts.
func TestNoCheckStartsWhileASetWaits(t *testing.T) {
	w := newWorld(t)
	w.tracker.down = errors.New("down")
	w.day(1, setOut("1 gone", "a"), 0)
	w.day(2, found("0 gone", "", "", ""), 0)
	if w.state().Pending == nil || len(w.jobs.jobs) != 1 {
		t.Errorf("a check started with a set waiting: %d jobs, %+v", len(w.jobs.jobs), w.state())
	}
}

// Claim 4: an answer an earlier run left is not this run's: the job that leaves nothing, or an answer that started
// before it, is a failed run that files nothing.
func TestAnAnswerAnEarlierRunLeftIsNotThisRuns(t *testing.T) {
	w := newWorld(t)
	w.day(1, setOut("1 gone", "a"), 0)
	if err := os.WriteFile(filepath.Join(w.dir, checkName, AnswerName), []byte(`{"started":"2026-12-01T04:00:00.000000+00:00","summary":"old","finding":{"key":"a","title":"t","text":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	w.jobs.idle = true
	w.day(2, setOut("1 gone", "z"), 0)
	if r := w.last(); r["result"] != "failed" || len(w.tracker.created) != 1 || w.state().Filed != "a" {
		t.Errorf("an old answer was taken: %v, %v, %+v", r, w.tracker.created, w.state())
	}
}

// Claim 6: two checks of a project never share a state or an answer.
func TestTwoChecksOfAProjectKeepTheirOwnStateAndAnswer(t *testing.T) {
	w := newWorld(t)
	w.day(1, setOut("1 gone", "a"), 0)
	other := New("other", w.dir, w.tracker)
	if err := other.save(state{Filed: "b"}); err != nil {
		t.Fatal(err)
	}
	if w.state().Filed != "a" || other.load().Filed != "b" {
		t.Errorf("the states: %+v and %+v", w.state(), other.load())
	}
	if _, ok := other.readAnswer(); ok {
		t.Errorf("another check read this check's answer")
	}
	for _, p := range []string{filepath.Join(w.dir, "watch", AnswerName), filepath.Join(w.dir, "watch-filed.json"), filepath.Join(w.dir, "other-filed.json")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%v", err)
		}
	}
}

// The command prints one JSON object and nothing else: exact key names, one finding with all three of its texts, one
// line for the key and the title, no backtick in the key (it ends the line that names the set).
func TestOnlyOneJSONObjectWithTheRightKeysIsAnAnswer(t *testing.T) {
	good := map[string]bool{
		`{"summary":"0 gone"}`:                                                     true,
		`{"summary":"0 gone","finding":null}`:                                      true,
		" \n" + setOut("1 gone", "a b") + "\n":                                     true,
		`{"summary":"x","finding":{"key":"k","title":"t"}}`:                        false,
		`{"summary":"x","finding":{"key":"k","title":"t","text":"x","more":1}}`:    false,
		`{"summary":"x","finding":{"key":"a` + "`" + `b","title":"t","text":"x"}}`: false,
		`{"summary":"x","finding":{"key":"a\nb","title":"t","text":"x"}}`:          false,
		`{"summary":"x","finding":{"key":"k","title":"t\nu","text":"x"}}`:          false,
		`{"SUMMARY":"x"}`:                 false,
		`{"summary":"  "}`:                false,
		`{"summary":"x","finding":[]}`:    false,
		`{"summary":"x"} {"summary":"y"}`: false,
		`{"summary":"x"} trailing`:        false,
		`null`:                            false,
		``:                                false,
	}
	for out, ok := range good {
		if _, _, err := Parse(out); (err == nil) != ok {
			t.Errorf("%q: error %v, want it to be accepted: %v", out, err, ok)
		}
	}
}

// A set that waited for its filing is filed by the retry of a later day, and that retry is the day's check: no new run
// starts that day, and the next day's does.
func TestTheRetryThatFilesAWaitingSetIsTheDaysCheck(t *testing.T) {
	w := newWorld(t)
	w.tracker.down = errors.New("Linear is down")
	w.day(1, setOut("1 gone", "a"), 0)
	if r := w.last(); r["result"] != "failed" || r["ref"] != nil {
		t.Fatalf("the failed run: %v", r)
	}
	w.tracker.down = nil
	w.day(2, setOut("2 gone", "b"), 0)
	if len(w.tracker.created) != 1 || w.state().Filed != "a" || w.state().Pending != nil {
		t.Fatalf("the retry: %v, %+v", w.tracker.created, w.state())
	}
	if _, claimed := w.store.objects["sweep-days/watch/2026-12-02.json"]; claimed || w.last()["result"] != "failed" {
		t.Errorf("a check ran on the day of the retry: %v", w.last())
	}
	w.day(3, setOut("2 gone", "b"), 0)
	if r := w.last(); r["result"] != "gone" || len(w.tracker.created) != 2 {
		t.Errorf("the next day: %v, %d issues", r, len(w.tracker.created))
	}
}

// A set whose filing failed is not lost when the state that keeps it cannot be written either: it is filed from memory.
func TestAFailedFilingIsKeptInMemoryWhenItsStateCannotBeWritten(t *testing.T) {
	w := newWorld(t)
	w.tracker.down = errors.New("Linear is down")
	blocker := w.task.statePath() + ".tmp"
	if err := os.Mkdir(blocker, 0o755); err != nil { // the state cannot be written while a folder sits where its temp file goes
		t.Fatal(err)
	}
	w.day(1, found("1 gone", "a", "Gone: a", "the first text"), 0)
	w.tracker.down = nil
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if again, _ := w.sched.Tick(t.Context()); !strings.Contains(again, "filed ACME-10") || len(w.tracker.created) != 1 || w.state().Filed != "a" {
		t.Fatalf("the set was lost: %q %v %+v", again, w.tracker.created, w.state())
	}
}

// An open issue another check filed for the same key is not this check's; one filed before the check line existed (no such
// line) is, when its title is the set's.
func TestAnIssueAnotherCheckFiledForTheSameKeyIsNotTaken(t *testing.T) {
	w := newWorld(t)
	w.tracker.open = []suite.Issue{{Identifier: "ACME-3", Title: "Gone: a", Text: "Details\n\nCheck: `other`\nSet: `a`"},
		{Identifier: "ACME-4", Title: "Gone: c", Text: "Details\n\nSet: `c`"},
		{Identifier: "ACME-5", Title: "A first check's", Text: "Details\n\nSet: `d`"}}
	w.day(1, setOut("1 gone", "a"), 0)
	if r := w.last(); r["ref"] != "ACME-10" || len(w.tracker.created) != 1 {
		t.Fatalf("another check's issue was taken: %v, %v", r, w.tracker.created)
	}
	w.day(2, setOut("1 gone", "c"), 0)
	if r := w.last(); r["ref"] != "ACME-4" || len(w.tracker.created) != 1 {
		t.Errorf("an issue from before the check line was filed again: %v, %v", r, w.tracker.created)
	}
	w.day(3, setOut("1 gone", "d"), 0)
	if r := w.last(); r["ref"] != "ACME-11" || len(w.tracker.created) != 2 {
		t.Errorf("an older issue with another title was taken: %v, %v", r, w.tracker.created)
	}
}

// A set whose filing failed and whose state could not be written is not lost with the process: the job's answer, which
// outlives it, says what is still to file.
func TestASetWhoseFilingAndStateWriteFailedIsFiledAfterARestart(t *testing.T) {
	dir := t.TempDir()
	answer := `{"started":"2026-12-19T03:00:01Z","summary":"one","finding":{"key":"k","title":"t","text":"x"}}`
	if err := os.MkdirAll(filepath.Join(dir, "daily"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "daily", AnswerName), []byte(answer), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "daily-filed.json.tmp"), 0o755); err != nil { // the state cannot be written
		t.Fatal(err)
	}
	down := &tracker{down: errors.New("Linear is down")}
	first := New("daily", dir, down)
	first.Begun(time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC))
	if out, err := first.Finish(t.Context(), daemon.Job{Started: time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)}, time.Now()); err != nil || out.Result != resultFailed {
		t.Fatalf("setup: %+v, %v", out, err)
	}
	if err := os.Remove(filepath.Join(dir, "daily-filed.json.tmp")); err != nil {
		t.Fatal(err)
	}
	up := &tracker{}
	New("daily", dir, up).Look(t.Context(), time.Now())
	if len(up.created) != 1 {
		t.Fatalf("the waiting set was not filed after a restart: %d issues", len(up.created))
	}
}
