package pmcheck

import (
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Claims 3 and 9: a closed terminal is left out and any other failed label read shows on its line; the caller's own
// space and every pm=steer session elsewhere are listed, each once; a machine that is not connected is named.
func TestSessions(t *testing.T) {
	r, _ := workingRig(t)
	a := r.sh.answers
	a["hc ls --json"] = out(`{"terminals":[
	  {"address":"t1","status":"idle","turn":4,"where":"dev / pm tab"},
	  {"address":"t2","status":"working","turn":7,"where":"dev / plan-x"},
	  {"address":"t3","status":"idle","turn":1,"where":"dev / closed"},
	  {"address":"t4","status":"idle","turn":0,"where":"ops / lead"},
	  {"address":"t5","status":"idle","turn":1,"where":"devx / not mine"},
	  {"address":"t6","status":"working","turn":1,"where":"dev / broken"},
	  {"address":"t8","where":"dev / bare [x]*"},
	  {"address":"t10","status":"idle","turn":2,"where":"dev/home"},
	  {"address":"t11","status":"idle","turn":2,"where":"dev / shut"}],
	 "machines":[{"name":"pod1","state":"connected"},{"name":"pod2","state":"unreachable"}]}`)
	a["hc get t1 --json"] = out(`{"labels":{"pm":"pm"}}`)
	a["hc get t2 --json"] = out(`{"labels":{}}`)
	a["hc get t3 --json"] = Result{Code: 3, Stdout: `{"error":{"kind":"not_found","message":"no terminal \"t3\""}}`}
	a["hc get t6 --json"] = Result{Code: 1, Stderr: "boom\n"}
	a["hc get t10 --json"] = out(`{"labels":{"pm":"lead"}}`)
	a["hc get t11 --json"] = Result{Code: 3, Stderr: `{"error":{"kind":"not_found","message":"no terminal"}}`}
	a["hc get t4 --json"] = out(`{"labels":{"pm":"steer"}}`)
	a["hc get t9 --json"] = Result{Code: 3, Stderr: `{"error":{"kind":"not_found","message":"no terminal"}}`}
	a["hc get t8 --json"] = out(`{"labels":{"pm":"steer"}}`)
	a["hc ls --json --label pm=steer"] = out(`{"terminals":[{"address":"t2","status":"working","turn":7,"where":"dev / plan-x"},
	  {"address":"t4","status":"idle","turn":0,"where":"ops / lead"},{"address":"t9","where":"pods / z"}]}`)
	equal(t, "sessions", section(r.check(t), "sessions"),
		"t1 idle t4 pm tab pm=pm",
		"t2 working t7 plan-x",
		"t6 working t1 broken pm=FAILED: hc get: boom",
		"t8 bare [x]* pm=steer",
		"t10 idle t2 home pm=lead",
		"t4 idle t0 ops / lead pm=steer",
		"pod2: unreachable")

	// The caller's own terminal is not in the list: that is said on its own line, and the steer sessions and the
	// machines still print.
	r.deps.Env = []string{"HC_TERMINAL_ID=t99"}
	equal(t, "caller missing", section(r.check(t), "sessions"),
		"FAILED: hc ls: HC_TERMINAL_ID t99 is not in the list",
		"t2 working t7 dev / plan-x",
		"t4 idle t0 ops / lead pm=steer",
		"pod2: unreachable")

	r, _ = workingRig(t)
	r.deps.Env = nil
	equal(t, "outside Herdr", section(r.check(t), "sessions"), "not in a Herdr terminal")
	if r.sh.ran("hc ") {
		t.Error("hc ran outside Herdr")
	}
}

// Claim 5: two products of one team and label give one set of lists, complete and filtered by that label; another
// label of the same team gets its own headings.
func TestListsOfOneTeamAndLabelAreSharedAndComplete(t *testing.T) {
	web := labelled("web")
	a, b := product(t, "a", web), product(t, "b", web)
	c := product(t, "c", labelled("ops"))
	url, seen := linearServer(t, func(f map[string]any, after string) string {
		text := fmt.Sprint(f)
		status, _ := f["state"].(map[string]any)["name"].(map[string]any)
		switch {
		case strings.Contains(text, "ops"):
			if status["eqIgnoreCase"] == "In Review" {
				return page("", "ABC-5|In Review|Ops review")
			}
		case !strings.Contains(text, "web"):
		case strings.Contains(text, "needs owner"):
			return page("", "ABC-1|In Progress|One", "ABC-9|Todo|Nine")
		case status["eqIgnoreCase"] == "In Progress" && after == "":
			return page("next", "ABC-1|In Progress|One")
		case status["eqIgnoreCase"] == "In Progress":
			return page("", "ABC-2|In Progress|Two")
		case status["eqIgnoreCase"] == "Refined":
			return page("", "ABC-3|Refined|Three")
		}
		return page("")
	})
	r := newRig(t, settingsToml(a, a, b, c))
	r.deps.Env = []string{"LINEAR_API_URL=" + url}
	for dir, repo := range map[string]string{a: "acme/a", b: "acme/b", c: "acme/c"} {
		r.remote(dir, repo)
	}
	got := r.check(t)
	equal(t, "web In Progress", section(got, "ABC/web In Progress"), "ABC-1 One", "ABC-2 Two")
	equal(t, "web Refined", section(got, "ABC/web Refined"), "ABC-3 Three")
	equal(t, "web needs owner", section(got, "ABC/web needs owner"), "ABC-1", "ABC-9 [Todo] Nine")
	equal(t, "ops In Review", section(got, "ABC/ops In Review"), "ABC-5 Ops review")
	if strings.Contains(got, "== ABC ") {
		t.Errorf("a list without its label:\n%s", got)
	}
	filters := seen()
	// four lists for each of two labels, and the web In Progress list has two pages
	if len(filters) != 9 {
		t.Errorf("%d requests, want 9", len(filters))
	}
	for _, f := range filters {
		if !strings.Contains(fmt.Sprint(f["state"]), "completed canceled duplicate") {
			t.Errorf("a list that is not open only: %v", f)
		}
	}
}

// Claim 6: with no login in the environment the login is login_from's, whatever the current folder; one in the
// environment wins.
func TestLoginIsLoginFromsWhateverTheCurrentFolder(t *testing.T) {
	login := t.TempDir()
	secrets := filepath.Join(t.TempDir(), "keys.env")
	if err := os.WriteFile(secrets, []byte("LINEAR_API_KEY=lin_made_up_key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(login, ".env"), []byte("SECRETS_FILES="+filepath.ToSlash(secrets)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, c := range []struct {
		env  []string
		want string
	}{{nil, "lin_made_up_key"}, {[]string{"LINEAR_API_KEY=lin_from_environment"}, "lin_from_environment"}} {
		ck := &checker{Deps: Deps{Env: c.env, Home: t.TempDir()}, set: Settings{LoginFrom: login}}
		if got, err := ck.linearEnv().FindSetting("LINEAR_API_KEY"); err != nil || got != c.want {
			t.Errorf("env %v: login %q, %v", c.env, got, err)
		}
	}
}

// Claim 8: a product that cannot be read, or lacks a key, fails only its own parts and says which key.
func TestProductThatCannotBeReadFailsAlone(t *testing.T) {
	good, goodDir := workingRig(t)
	missingFolder := filepath.Join(t.TempDir(), "gone")
	noFile := product(t, "nofile", "")
	noKeys := product(t, "nokeys", "[dev_pod]\nconfig = \"x\"\n")
	broken := product(t, "broken", "linear_team = [")
	r := newRig(t, settingsToml(missingFolder, goodDir, missingFolder, noFile, noKeys, broken))
	r.deps = good.deps
	r.deps.Home = r.home
	r.sh = good.sh
	r.deps.Run = r.sh
	r.remote(noKeys, "acme/gadgets")
	r.remote(noFile, "acme/nofile")
	got := r.check(t)
	for _, dir := range []string{missingFolder, noFile, broken} {
		lines := section(got, dir)
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "FAILED: ") || !strings.Contains(lines[0], filepath.Join(dir, "factory.toml")) {
			t.Errorf("%s: %q", dir, lines)
		}
	}
	file := filepath.Join(noKeys, "factory.toml")
	equal(t, "no team", section(got, "acme/gadgets Linear"), "FAILED: "+file+": linear_team is missing")
	equal(t, "no base", section(got, "acme/gadgets"), "FAILED: "+file+": [plan] base is missing")
	equal(t, "the good one", section(got, "acme/widgets main"), "abc1234 first")
	equal(t, "a missing key fails only what needs it", section(got, "pods acme/gadgets"), "p1 x 1m $0.10 idle")
}

// Claim 12: a product with no [dev_pod] table runs no dev-pod; a failed list says FAILED; claim 17's pods: an ended
// pod, which is not on the list, has no line.
func TestDevPodsOnlyForProductsWithTheTable(t *testing.T) {
	r, dir := workingRig(t)
	plain := product(t, "plain", plainFactory)
	r.remote(plain, "acme/plain")
	r.sh.answers["fomo dev-pod list --json"] = out(`[
	  {"name":"p1","plan":"fomo-1","age_s":5400,"cost":0.5,"state":"working","unpushed":true},
	  {"name":"p2","plan":"fomo-2","age_s":600,"cost":0.1,"state":"","unpushed":null}]`)
	if err := os.WriteFile(filepath.Join(fmplace.Dir(r.home), "pm.toml"), []byte(settingsToml(dir, dir, plain)), 0o644); err != nil {
		t.Fatal(err)
	}
	got := r.check(t)
	equal(t, "pods", section(got, "pods acme/widgets"), "p1 fomo-1 1h30m $0.50 working unpushed", "p2 fomo-2 10m $0.10 can't tell unpushed can't tell")
	if section(got, "pods acme/plain") != nil || strings.Count(strings.Join(r.sh.calls, "\n"), "dev-pod") != 1 {
		t.Errorf("a product without the table ran dev-pod: %v", r.sh.calls)
	}
	off := product(t, "off", "dev_pod = false\n"+plainFactory)
	r.remote(off, "acme/off")
	if err := os.WriteFile(filepath.Join(fmplace.Dir(r.home), "pm.toml"), []byte(settingsToml(dir, dir, plain, off)), 0o644); err != nil {
		t.Fatal(err)
	}
	if section(r.check(t), "pods acme/off") != nil || strings.Count(strings.Join(r.sh.calls, "\n"), "dev-pod") != 2 {
		t.Errorf("dev_pod = false ran dev-pod: %v", r.sh.calls)
	}
	r.sh.answers["fomo dev-pod list --json"] = Result{Code: 3, Stderr: "dev-pod: the pool gave no answer\n"}
	equal(t, "failed", section(r.check(t), "pods acme/widgets"), "FAILED: dev-pod list: dev-pod: the pool gave no answer")
}

// Claim 15: a pull request's tests read as failed, running, passed or none from both kinds of entry GitHub gives, and
// never as passed while one runs or has failed; a check that failed and then passed on the same head reads as passed.
func TestPullRequestTests(t *testing.T) {
	run := func(name, status, conclusion, started string) check {
		return check{Typename: "CheckRun", Name: name, Status: status, Conclusion: conclusion, StartedAt: started}
	}
	status := func(name, state string) check {
		return check{Typename: "StatusContext", Context: name, State: state, StartedAt: "2026-12-20T10:00:00Z"}
	}
	const t1, t2 = "2026-12-20T10:00:00Z", "2026-12-20T11:00:00Z"
	for _, c := range []struct {
		name   string
		checks []check
		want   string
	}{
		{"none", nil, "no tests"},
		{"both kinds passed", []check{run("Check", "COMPLETED", "SUCCESS", t1), status("landing/tests", "SUCCESS")}, "tests passed"},
		{"one still runs", []check{run("a", "COMPLETED", "SUCCESS", t1), run("b", "IN_PROGRESS", "", t1)}, "tests running"},
		{"a status pending", []check{status("landing/tests", "PENDING")}, "tests running"},
		{"failed while another runs", []check{run("b", "IN_PROGRESS", "", t1), run("a", "COMPLETED", "FAILURE", t1)}, "tests failed: a"},
		{"a status failed", []check{status("landing/tests", "FAILURE"), run("Check", "COMPLETED", "FAILURE", t1)}, "tests failed: landing/tests, Check"},
		{"failed then passed on the head", []check{run("a", "COMPLETED", "FAILURE", t1), run("a", "COMPLETED", "SUCCESS", t2)}, "tests passed"},
		{"the newest listed first", []check{run("a", "COMPLETED", "SUCCESS", t2), run("a", "COMPLETED", "FAILURE", t1)}, "tests passed"},
		{"passed then rerun and queued", []check{run("a", "COMPLETED", "SUCCESS", t1), run("a", "QUEUED", "", "0001-01-01T00:00:00Z")}, "tests running"},
		{"passed then failed", []check{run("a", "COMPLETED", "SUCCESS", t1), run("a", "COMPLETED", "FAILURE", t2)}, "tests failed: a"},
		{"cancelled is not passed", []check{run("a", "COMPLETED", "CANCELLED", t1)}, "tests failed: a"},
		{"a failed status beside a passed run of one name", []check{status("x", "FAILURE"), run("x", "COMPLETED", "SUCCESS", t2)}, "tests failed: x"},
		{"skipped is not a failure", []check{run("a", "COMPLETED", "SKIPPED", t1)}, "tests passed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := testsWord(c.checks); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}

	r, _ := workingRig(t)
	r.sh.answers["gh pr list --state open --limit 1000 --repo acme/widgets --json number,title,headRefName,isDraft,reviewDecision,mergeable,statusCheckRollup"] = out(`[
	 {"number":4,"title":"Add x","headRefName":"x","isDraft":true,"reviewDecision":"APPROVED","mergeable":"UNKNOWN","statusCheckRollup":[{"__typename":"CheckRun","name":"Check","status":"COMPLETED","conclusion":"SUCCESS","startedAt":"2026-12-20T10:00:00Z"}]},
	 {"number":5,"title":"Fix y","headRefName":"y","isDraft":false,"reviewDecision":"REVIEW_REQUIRED","mergeable":"CONFLICTING","statusCheckRollup":[]},
	 {"number":6,"title":"Z","headRefName":"z","isDraft":false,"reviewDecision":"CHANGES_REQUESTED","mergeable":"MERGEABLE","statusCheckRollup":[]}]`)
	equal(t, "PRs", section(r.check(t), "PRs acme/widgets"),
		"#4 Add x (x) tests passed approved conflicts unknown draft",
		"#5 Fix y (y) no tests needs approval conflicts",
		"#6 Z (z) no tests changes requested")
}

// Claim 16: the default branch shows a workflow only when its newest finished run failed; and a failed fetch is said
// above the last known commits.
func TestDefaultBranch(t *testing.T) {
	r, _ := workingRig(t)
	a := r.sh.answers
	a["git fetch -q origin"] = Result{Code: 128, Stderr: "fatal: unable to access\n"}
	a["git log --oneline -3 origin/main --"] = out("c3 third\nc2 second\nc1 first\n")
	a["gh run list --repo acme/widgets --branch main --limit 100 --json workflowName,status,conclusion,headSha"] = out(`[
	 {"workflowName":"Check","status":"completed","conclusion":"failure","headSha":"aaaaaaa1111"},
	 {"workflowName":"Check","status":"completed","conclusion":"success","headSha":"bbbbbbb2222"},
	 {"workflowName":"Release","status":"completed","conclusion":"cancelled","headSha":"ccccccc"},
	 {"workflowName":"Release","status":"completed","conclusion":"success","headSha":"ddddddd"},
	 {"workflowName":"Lint","status":"completed","conclusion":"success","headSha":"eeeeeee"},
	 {"workflowName":"Lint","status":"completed","conclusion":"failure","headSha":"fffffff"},
	 {"workflowName":"Docs","status":"completed","conclusion":"skipped","headSha":"1111111"},
	 {"workflowName":"Docs","status":"completed","conclusion":"timed_out","headSha":"2222222"},
	 {"workflowName":"Deploy","status":"in_progress","conclusion":"","headSha":"3333333"},
	 {"workflowName":"Deploy","status":"completed","conclusion":"success","headSha":"4444444"}]`)
	equal(t, "branch", section(r.check(t), "acme/widgets main"),
		"FAILED: git fetch: fatal: unable to access", "c3 third", "c2 second", "c1 first",
		"Check failed on aaaaaaa", "Docs failed on 2222222")
}

// Claim 17: an offline Needs you list reads as FAILED with the old lines under it; an answered question does not
// read as waiting; without needs_you the program is not run.
func TestNeedsYou(t *testing.T) {
	r, dir := workingRig(t)
	if got := r.check(t); strings.Contains(got, "needs you") || r.sh.ran("needs-you") {
		t.Errorf("needs-you ran without the setting:\n%s", got)
	}
	file := filepath.Join(dir, "ny.toml")
	if err := os.WriteFile(filepath.Join(fmplace.Dir(r.home), "pm.toml"), []byte(settingsToml(dir, dir)+"needs_you = \""+filepath.ToSlash(file)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seen := r.deps.Now().Add(-90 * time.Minute).Format(time.RFC3339)
	r.sh.answers["fomo needs-you list --config "+file] = out(fmt.Sprintf(`{"at":"2026-12-20T12:00:00Z","offline":true,"error":"broker unreachable","sources":[
	 {"source":"pc.laptop","last_seen":%q,"out_of_reach":true,"questions":[]},
	 {"source":"pod.quiet","last_seen":%q,"out_of_reach":true,"questions":[]},
	 {"source":"pod.asks","last_seen":%q,"out_of_reach":true,"questions":[
	    {"agent_key":"K1","title":"Which\n\n== way?","kind":"question","why":"long","where":"t4"},
	    {"agent_key":"K2","title":"Done already","kind":"question","answer":{"state":"pending"}},
	    {"agent_key":"K3","title":"Lost one","kind":"question","answer":{"state":"failed","reason":"tab closed"}},
	    {"agent_key":"K4","title":"Ship x","kind":"pr","where":"https://example.test/acme/widgets/pull/4"},
	    {"agent_key":"K5","title":"Ship z","kind":"pr","where":"https://example.test/other/repo/pull/9"}],
	  "lost":[{"agent_key":"K6","reason":"question gone"}]},
	 {"source":"pc.here","last_seen":%q,"questions":[]}]}`, seen, seen, seen, seen))
	equal(t, "needs you", section(r.check(t), "needs you"),
		"FAILED: broker unreachable",
		"pc.laptop last seen 90 min ago",
		"K1 Which == way?", "K2 Done already answered", "K3 Lost one answer failed: tab closed",
		"K5 Ship z https://example.test/other/repo/pull/9",
		"K6 answer lost: question gone",
		"pod.asks last seen 90 min ago")

	// A reply that is null, or has no sources, is not an empty list.
	for _, reply := range []string{"null", `{"offline":false}`, `{"sources":null}`} {
		r.sh.answers["fomo needs-you list --config "+file] = out(reply)
		equal(t, "reply "+reply, section(r.check(t), "needs you"), "FAILED: needs-you list: the reply has no sources")
	}
}
