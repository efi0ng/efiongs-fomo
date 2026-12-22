package main

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

const slowRecord = `{"type":"test","id":"t.t::slow","outcome":"passed","setup":0,"call":3.5,"teardown":0}` + "\n"

func TestANewTestOverItsCapStopsAFinalSubmitAndOnlyADraftReportsIt(t *testing.T) {
	root := t.TempDir()
	gitfixture.Write(t, root, "factory.toml", strings.Replace(settings, "[quality]", "[quality]\ntime_budgets = \"b.toml\"\nslow_approved = \"a.toml\"", 1))
	gitfixture.Write(t, root, "b.toml", "tiers = [3, 5]\n[budgets]\nordinary = 3\n")
	gitfixture.Write(t, root, "log.jsonl", `{"type":"run","failures":0}`+"\n"+slowRecord)
	gitfixture.Write(t, root, "ids", "t.t::slow\n")
	args := []string{"new-tests", "--root", root, "--log", root + "/log.jsonl", "--ids", root + "/ids"}
	code, out, _ := runWith(args...)
	if code != 1 || !strings.Contains(out, "new test OVER      3.50 s of 3 s  t.t::slow") ||
		!strings.Contains(out, "over its 3 s cap: make it faster, or ask the owner to approve an exception in a.toml") {
		t.Errorf("a final submit: exit %d\n%s", code, out)
	}
	if code, again, _ := runWith(append(args, "--draft")...); code != 0 || again != out {
		t.Errorf("--draft reports the same and exits 0: %d\n%s", code, again)
	}
	gitfixture.Write(t, root, "a.toml", "[[approved]]\ntest = \"t.t::slow\"\nseconds = 5\nreason = \"r\"\napproved_by = \"owner\"\ndate = \"2026-12-01\"\nfollow_up = \"f\"\n")
	if code, out, _ := runWith(args...); code != 0 || !strings.Contains(out, "new test ok        3.50 s of 5 s") {
		t.Errorf("an approved time is the cap: exit %d\n%s", code, out)
	}
	// an id is a line, and may hold spaces
	gitfixture.Write(t, root, "log.jsonl", `{"type":"run","failures":0}`+"\n"+strings.NewReplacer("t.t::slow", "t.t::slow[a b]", "3.5", "1").Replace(slowRecord))
	gitfixture.Write(t, root, "ids", "\n t.t::slow[a b] \n")
	if code, out, _ := runWith(args...); code != 0 || !strings.Contains(out, "t.t::slow[a b]") {
		t.Errorf("an id with a space: exit %d\n%s", code, out)
	}
}

func TestRerunIDsListTheFailedTestsOnlyAfterTheFailedStatusAndListsExitOneOnAFault(t *testing.T) {
	root := t.TempDir()
	gitfixture.Write(t, root, "factory.toml", strings.Replace(settings, "[quality]", "[quality]\ntime_budgets = \"b.toml\"\ntests_failed_status = 7", 1))
	gitfixture.Write(t, root, "b.toml", "tiers = [3]\n[budgets]\nordinary = 3\n")
	gitfixture.Write(t, root, "log.jsonl", `{"type":"run","failures":1}`+"\n"+`{"type":"test","id":"x::a","outcome":"failed","setup":0,"call":1,"teardown":0}`+"\n")
	if code, out, _ := runWith("rerun-ids", "--root", root, "--log", root+"/log.jsonl", "--status", "7"); code != 0 || out != "x::a\n" {
		t.Errorf("the project's failed status: %d %q", code, out)
	}
	if code, out, _ := runWith("rerun-ids", "--root", root, "--log", root+"/log.jsonl", "--status", "1"); code != 1 || out != "" {
		t.Errorf("another status: %d %q", code, out)
	}
	if code, _, _ := runWith("rerun-ids", "--root", root, "--log", root+"/log.jsonl", "--status", "7", "--cap", "16"); code != exitUsage {
		t.Errorf("a cap above the shared maximum: %d", code)
	}
	if code, out, _ := runWith("lists", "--root", root); code != 0 || out != "lists: all parse\n" {
		t.Errorf("%d %q", code, out)
	}
	gitfixture.Write(t, root, "b.toml", "tiers = [3]\n[budgets]\nordinary = 4\n")
	if code, out, _ := runWith("lists", "--root", root); code != 1 || !strings.Contains(out, "fault  ") || !strings.Contains(out, "b.toml") {
		t.Errorf("%d %q", code, out)
	}
}
