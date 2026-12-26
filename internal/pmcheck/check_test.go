package pmcheck

import (
	"context"
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// slowHC delays the hc calls so the sessions are the last part read, yet the first printed.
type slowHC struct{ *script }

func (s slowHC) Run(ctx context.Context, c Call) Result {
	if c.Argv[0] == "hc" {
		time.Sleep(150 * time.Millisecond)
	}
	return s.script.Run(ctx, c)
}

// workingRig is one product with every program answering and one thing to say in each part.
func workingRig(t *testing.T) (*rig, string) {
	t.Helper()
	dir := product(t, "widgets", plainFactory+"[dev_pod]\nconfig = \"x\"\n")
	url, _ := linearServer(t, func(f map[string]any, _ string) string {
		if name, _ := f["state"].(map[string]any)["name"].(map[string]any); name["eqIgnoreCase"] == "In Progress" {
			return page("", "ABC-1|In Progress|One")
		}
		return page("")
	})
	r := newRig(t, settingsToml(dir, dir))
	r.deps.Env = []string{"HC_TERMINAL_ID=t1", "LINEAR_API_URL=" + url}
	r.remote(dir, "acme/widgets")
	a := r.sh.answers
	a["hc ls --json"] = out(`{"terminals":[{"address":"t1","status":"idle","turn":2,"where":"dev / pm"}]}`)
	a["hc get t1 --json"] = out(`{"labels":{"pm":"pm"}}`)
	a["hc ls --json --label pm=steer"] = out(`{"terminals":[]}`)
	a["fomo dev-pod list --json"] = out(`[{"name":"p1","plan":"x","age_s":60,"cost":0.1,"state":"idle","unpushed":false}]`)
	a["git fetch -q origin"] = out("")
	a["git log --oneline -3 origin/main --"] = out("abc1234 first\n")
	a["gh run list --repo acme/widgets --branch main --limit 100 --json workflowName,status,conclusion,headSha"] = out("[]")
	a["gh pr list --state open --limit 1000 --repo acme/widgets --json number,title,headRefName,isDraft,reviewDecision,mergeable,statusCheckRollup"] =
		out(`[{"number":4,"title":"Add x","headRefName":"x","isDraft":false,"reviewDecision":"","mergeable":"MERGEABLE","statusCheckRollup":[]}]`)
	return r, dir
}

// Claims 4 and 14: the parts print in their order whichever is read first; an empty part leaves no heading, and a
// check with nothing in it says so.
func TestPartsPrintInOrderAndEmptyOnesNotAtAll(t *testing.T) {
	r, dir := workingRig(t)
	file := filepath.Join(dir, "ny.toml")
	if err := os.WriteFile(filepath.Join(fmplace.Dir(r.home), "pm.toml"), []byte(settingsToml(dir, dir)+"needs_you = \""+filepath.ToSlash(file)+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fmplace.Dir(r.home), "page.md"), []byte(strings.Repeat("x", 3001)), 0o644); err != nil {
		t.Fatal(err)
	}
	r.sh.answers["fomo needs-you list --config "+file] = out(`{"sources":[{"source":"pc.here","questions":[{"agent_key":"K1","title":"Which way?","kind":"question"}]}]}`)
	r.deps.Run = slowHC{r.sh}
	got := r.check(t)
	order := []string{"== sessions", "== needs you", "== pods acme/widgets", "== acme/widgets main", "== PRs acme/widgets", "== ABC In Progress", "page.md is 3001 bytes"}
	last := -1
	for _, h := range order {
		i := strings.Index(got, h)
		if i <= last {
			t.Fatalf("%q out of order in:\n%s", h, got)
		}
		last = i
	}
	if strings.Contains(got, "In Review") || strings.Contains(got, "Refined") {
		t.Errorf("an empty part has a heading:\n%s", got)
	}

	// Everything empty: the own terminal closed between the two calls, and no commit, run or pull request.
	r, _ = workingRig(t)
	a := r.sh.answers
	a["hc get t1 --json"] = Result{Code: 3, Stdout: `{"error":{"kind":"not_found","message":"no terminal"}}`}
	delete(a, "fomo dev-pod list --json")
	a["fomo dev-pod list --json"] = out("[]")
	a["git log --oneline -3 origin/main --"] = out("")
	a["gh pr list --state open --limit 1000 --repo acme/widgets --json number,title,headRefName,isDraft,reviewDecision,mergeable,statusCheckRollup"] = out("[]")
	r.deps.Env = r.deps.Env[:1]
	r.deps.Env = append(r.deps.Env, "LINEAR_API_URL="+emptyLinear(t))
	if got := r.check(t); got != "nothing to report\n" {
		t.Errorf("got %q", got)
	}
}

// Claim 1: no failure reads as an empty part, a missing program included.
func TestEveryFailureIsSaid(t *testing.T) {
	dir := product(t, "widgets", plainFactory+"[dev_pod]\nconfig = \"x\"\n")
	url, _ := linearServer(t, func(map[string]any, string) string { return `{"errors":[{"message":"boom"}]}` })
	r := newRig(t, settingsToml(dir, dir)+"needs_you = \""+filepath.ToSlash(filepath.Join(dir, "ny.toml"))+"\"\n")
	r.deps.Env = []string{"HC_TERMINAL_ID=t1", "LINEAR_API_URL=" + url}
	r.remote(dir, "acme/widgets")
	const missing = "FAILED: %s: executable file not found in $PATH"
	got := r.check(t)
	for heading, prog := range map[string]string{"sessions": "hc ls", "needs you": "needs-you list", "pods acme/widgets": "dev-pod list",
		"PRs acme/widgets": "gh pr list"} {
		equal(t, heading, section(got, heading), fmt.Sprintf(missing, prog))
	}
	equal(t, "branch", section(got, "acme/widgets main"), fmt.Sprintf(missing, "git fetch"), fmt.Sprintf(missing, "git log"), fmt.Sprintf(missing, "gh run list"))
	equal(t, "linear", section(got, "Linear"), "FAILED: linear: Linear error: boom")
	if strings.Contains(got, "ABC In Progress") {
		t.Errorf("one reason for every list is said once:\n%s", got)
	}

	// A program that ran and failed gives the last line of its error, cut at 200 characters.
	prs := "gh pr list --state open --limit 1000 --repo acme/widgets --json number,title,headRefName,isDraft,reviewDecision,mergeable,statusCheckRollup"
	r.sh.answers[prs] = Result{Code: 1, Stderr: "noise\nHTTP 401: " + strings.Repeat("é", 300) + "\n"}
	line := section(r.check(t), "PRs acme/widgets")[0]
	if !strings.HasPrefix(line, "FAILED: gh pr list: HTTP 401: éé") || utf8.RuneCountInString(line) != 200 {
		t.Errorf("%d characters: %.60s", utf8.RuneCountInString(line), line)
	}

	// Git's reason is its first "fatal:" or "error:" line, not the advice that follows it.
	r.sh.answers[prs] = Result{Code: 128, Stderr: "fatal: 'origin' does not appear to be a git repository\n" +
		"fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n"}
	equal(t, "git advice", section(r.check(t), "PRs acme/widgets"),
		"FAILED: gh pr list: fatal: 'origin' does not appear to be a git repository")
	r.sh.answers[prs] = Result{Code: 1, Stderr: "warning: noise\nerror: pathspec 'x' did not match\nhint: try again\n"}
	equal(t, "error line", section(r.check(t), "PRs acme/widgets"), "FAILED: gh pr list: error: pathspec 'x' did not match")
}

func emptyLinear(t *testing.T) string {
	url, _ := linearServer(t, func(map[string]any, string) string { return page("") })
	return url
}

// Claim 2: a time limit ends a program whose child process still holds its output open.
func TestRunnerEndsAProgramThatLeavesItsOutputHeld(t *testing.T) {
	t.Setenv("PMCHECK_TEST_CHILD", "parent")
	started := time.Now()
	r := ExecRunner{}.Run(context.Background(), Call{Argv: []string{os.Args[0]}, Timeout: 300 * time.Millisecond})
	if r.Err == nil || !strings.Contains(r.Err.Error(), "no answer in 300ms") {
		t.Errorf("err = %v", r.Err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
}

// Claim 11's other half and the page limits: each file's warning starts one byte over its own limit.
func TestPageLimitsStartOneByteOver(t *testing.T) {
	r, _ := workingRig(t)
	dir := fmplace.Dir(r.home)
	for _, c := range []struct {
		file    string
		size    int
		warning string
	}{
		{"page.md", 3000, ""}, {"page.md", 3001, "page.md is 3001 bytes, over 3000: prune it now"},
		{"notes.md", 2000, ""}, {"notes.md", 2001, "notes.md is 2001 bytes, over 2000: prune it now"},
	} {
		if err := os.WriteFile(filepath.Join(dir, c.file), []byte(strings.Repeat("x", c.size)), 0o644); err != nil {
			t.Fatal(err)
		}
		got := r.check(t)
		if has := strings.Contains(got, c.file+" is"); has != (c.warning != "") || c.warning != "" && !strings.Contains(got, c.warning+"\n") {
			t.Errorf("%s of %d bytes:\n%s", c.file, c.size, got)
		}
		_ = os.Remove(filepath.Join(dir, c.file))
	}
}
