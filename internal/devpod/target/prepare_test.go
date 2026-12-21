package target_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

const progressCanary, tsKeyCanary = "progress-canary-8d5e21", "tskey-canary-61fa0b"

func init() { canaries = append(canaries, progressCanary, tsKeyCanary) }

// fakeTokens is the broker's job token: it records what was asked, and answers with a file holding the canaries.
type fakeTokens struct {
	kinds, jobs []string
	err         error
}

func (f *fakeTokens) Token(_ context.Context, kind, job string) ([]byte, error) {
	f.kinds, f.jobs = append(f.kinds, kind), append(f.jobs, job)
	if f.err != nil {
		return nil, f.err
	}
	return json.Marshal(jobtoken.File{Token: progressCanary, TSAuthKey: tsKeyCanary, Broker: "nats://broker.example:4222"})
}

// rule answers a command whose line or script holds `has`; the first rule that matches wins.
type rule struct {
	has, out string
	code     uint32
}

// prep is a target whose shell answers by rules, the Factory's token broker, and what the session said and opened.
type prep struct {
	w      *world
	tokens *fakeTokens
	tab    *openTab
	said   []string
	tick   time.Time
	clone  string
	tree   string
}

func newPrep(t *testing.T, goos string, rules ...rule) *prep {
	t.Helper()
	w := newWorld(t, goos, modellogin.Answer{V: 1, Token: chatgptCanary})
	w.cfg.Report = &config.Report{Broker: "nats://broker.example:4222", DriverCredentialsFile: "driver.json", Kind: "dev"}
	p := &prep{w: w, tokens: &fakeTokens{}, tab: &openTab{}, tick: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), clone: w.tgt.Products["alpha"]}
	p.tree = p.clone + "-trees/p1"
	if w.windows() {
		p.tree = p.clone + `-trees\p1`
	}
	p.rules(rules...)
	return p
}

func (p *prep) rules(rules ...rule) {
	p.w.srv.Reply = func(line string) (string, uint32, bool) {
		s := script(line)
		for _, r := range rules {
			if strings.Contains(s, r.has) || strings.Contains(line, r.has) {
				return r.out, r.code, true
			}
		}
		return p.w.reply(line)
	}
}

// porcelain is `git worktree list --porcelain` of the clone with the plan's worktree on its branch.
func (p *prep) porcelain(plan string) string {
	slash := func(s string) string {
		if p.w.windows() {
			return strings.ReplaceAll(s, `\`, "/")
		}
		return s
	}
	return "worktree " + slash(p.clone) + "\nHEAD aaaa\nbranch refs/heads/main\n\nworktree " + slash(p.tree) + "\nHEAD bbbb\nbranch refs/heads/wip/" + plan + "\n"
}

func (p *prep) start(task session.Task, harness, cwd, token string) error {
	a := target.Product{Repo: "alpha", Root: "."}
	q := p.w.request(task, harness, []target.Product{a}, &a, cwd, token)
	q.Local, q.Tokens = p.tab, p.tokens
	q.Say = func(s string) { p.said = append(p.said, s) }
	q.Now = func() time.Time { p.tick = p.tick.Add(time.Second); return p.tick }
	return target.Start(context.Background(), q)
}

func plan(t *testing.T, name string) session.Task {
	t.Helper()
	task, err := session.ForPlan(name)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// ran is whether any command the target was sent holds the text.
func (p *prep) ran(text string) bool {
	for _, c := range p.w.srv.Commands() {
		if strings.Contains(script(c.Line), text) {
			return true
		}
	}
	return false
}

// line is the launcher line of the tab that was opened.
func (p *prep) line(t *testing.T) string {
	t.Helper()
	if len(p.tab.argv) != 1 {
		t.Fatalf("%d tabs were opened", len(p.tab.argv))
	}
	var space struct{ Argv []string }
	json.Unmarshal([]byte(p.tab.argv[0][3]), &space)
	return space.Argv[len(space.Argv)-1]
}

func (p *prep) tokenFile(t *testing.T) (file, text string) {
	t.Helper()
	for path, body := range p.w.uploads() {
		if strings.Contains(path, "tokens") {
			return path, body
		}
	}
	return "", ""
}

// nothingMade is claim 1: a refusal leaves no worktree, token, launcher or prompt, and no tab.
func (p *prep) nothingMade(t *testing.T) {
	t.Helper()
	if len(p.tokens.jobs) != 0 || len(p.w.uploads()) != 0 || len(p.tab.argv) != 0 || p.ran("fomo-agents install") {
		t.Errorf("a refusal left work behind: tokens asked %v, uploads %v, tabs %d", p.tokens.jobs, keys(p.w.uploads()), len(p.tab.argv))
	}
}

func eachSystem(t *testing.T, body func(t *testing.T, goos string)) {
	for _, goos := range []string{config.Linux, config.Windows} {
		t.Run(goos, func(t *testing.T) { body(t, goos) })
	}
}

// Claims 1 and 3: a harness with no login on the target is refused by name, with the `target login` line, before a worktree, a
// token, the launcher or the prompt is made; an older pod-login without `has` is a missing login.
func TestAMissingLoginIsRefusedByNameBeforeAnythingIsMade(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		for name, tc := range map[string]struct {
			harness string
			rule    rule
		}{
			"claude: no token line":     {"claude", rule{"CLAUDE_CODE_OAUTH_TOKEN", "", 1}},
			"pi: no openai entry":       {"pi", rule{"has pi", "missing\n", 0}},
			"opencode: no openai row":   {"opencode", rule{"has opencode", "missing\n", 0}},
			"pi: an older pod-login":    {"pi", rule{"has pi", "usage: pod-login\n", 2}},
			"opencode: no pod-login":    {"opencode", rule{"has opencode", "", 127}},
			"claude: the file is gone":  {"claude", rule{"CLAUDE_CODE_OAUTH_TOKEN", "", 2}},
			"pi: answers anything else": {"pi", rule{"has pi", "present?\n", 0}},
		} {
			t.Run(name, func(t *testing.T) {
				p := newPrep(t, goos, tc.rule)
				err := p.start(plan(t, "p1"), tc.harness, "", "")
				want := "dev-pod target login --target acct --harness " + tc.harness
				if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), tc.harness+" login") {
					t.Fatalf("the refusal: %v", err)
				}
				p.nothingMade(t)
				if p.ran("worktree list") || p.ran("plan new") {
					t.Error("the worktree was looked for before the login was checked")
				}
			})
		}
	})
}

// Claim 4: `plan new`'s refusal is shown in its own words and no token is asked for.
func TestAPlanNewRefusalShowsItsOwnWordsAndAsksForNoToken(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		words := "Not made: /home/u/a/.env is missing (required by [plan] copy)"
		p := newPrep(t, goos, rule{"worktree list", "worktree x\n", 0}, rule{"plan new", words + "\n", 1})
		err := p.start(plan(t, "p1"), "claude", "", "")
		if err == nil || !strings.Contains(err.Error(), words) || !strings.Contains(err.Error(), "plan new p1") {
			t.Fatalf("the refusal: %v", err)
		}
		p.nothingMade(t)
	})
}

// Claim 5: a worktree git lists whose folder is gone is refused naming `git worktree prune`, before the token.
func TestAListedWorktreeWhoseFolderIsGoneIsRefusedBeforeTheToken(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		p := newPrep(t, goos)
		p.rules(rule{"worktree list", p.porcelain("p1"), 0})
		err := p.start(plan(t, "p1"), "claude", "", "")
		if err == nil || !strings.Contains(err.Error(), "git -C "+p.clone+" worktree prune") || !strings.Contains(err.Error(), p.tree) {
			t.Fatalf("the refusal: %v", err)
		}
		p.nothingMade(t)
	})
}

// Claims 8 and the worktree decision: a plan's worktree is made by the clone's `plan new` (its stderr note beside the path) and used
// as it is when git lists it; the package is placed only where .fomo is missing, and a worktree that can have none is refused. The
// session starts in the worktree with the Factory's token and --report, and the token is in no command line or output.
func TestAPlanWorktreeIsMadeOrUsedAndThePackageIsPlacedOnlyWhereItIsMissing(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		agents := "[agents]\nharnesses = [\"claude\"]\n"
		t.Run("made, package placed", func(t *testing.T) {
			p := newPrep(t, goos)
			p.rules(rule{"worktree list", "worktree x\n", 0}, rule{"plan new", "carrying on from origin/wip/p1\n" + p.tree + "\n", 0},
				rule{"fomo-agents install", "placed 3 skills and 2 agents in " + p.tree + "\n", 0}, rule{"factory.toml", agents, 0})
			if err := p.start(plan(t, "p1"), "claude", "", ""); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(p.said, "\n"), "worktree: made "+p.tree) || !p.ran("fomo-agents install") || !p.ran(".fomo-bin") {
				t.Errorf("said %q", p.said)
			}
			file, text := p.tokenFile(t)
			job := p.tokens.jobs[0]
			if !strings.HasSuffix(strings.ReplaceAll(file, `\`, "/"), "/tokens/"+job+".json") || !strings.Contains(text, progressCanary) || p.tokens.kinds[0] != "dev" {
				t.Errorf("the token file %q holds %q for kind %v", file, text, p.tokens.kinds)
			}
			line := p.line(t)
			if goos == config.Windows {
				if !strings.Contains(line, `-Cwd "`+p.tree+`"`) || !strings.Contains(line, `-ProgressToken "`+file+`" -Report`) {
					t.Errorf("the line is %s", line)
				}
			} else if !strings.Contains(line, "--cwd '"+p.tree+"' --progress-token '"+file+"' --report") {
				t.Errorf("the line is %s", line)
			}
			p.w.noCanary(p.said...)
		})
		t.Run("carried on, package there", func(t *testing.T) {
			p := newPrep(t, goos)
			p.rules(rule{"worktree list", p.porcelain("p1"), 0})
			p.w.exists[p.tree] = true
			p.w.exists[p.tree+map[bool]string{true: `\.fomo`, false: "/.fomo"}[p.w.windows()]] = true
			if err := p.start(plan(t, "p1"), "claude", "", ""); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(p.said, "\n"), "worktree: carrying on in "+p.tree) || p.ran("plan new") || p.ran("fomo-agents install") || !strings.Contains(p.line(t), p.tree) {
				t.Errorf("said %q, line %s", p.said, p.line(t))
			}
		})
		t.Run("no package and no table", func(t *testing.T) {
			p := newPrep(t, goos)
			p.rules(rule{"worktree list", p.porcelain("p1"), 0}, rule{"factory.toml", "# no agents\n", 0})
			p.w.exists[p.tree] = true
			err := p.start(plan(t, "p1"), "claude", "", "")
			if err == nil || !strings.Contains(err.Error(), "no [agents] table") || p.ran("fomo-agents install") || len(p.tokens.jobs) != 0 || len(p.tab.argv) != 0 {
				t.Errorf("the refusal: %v", err)
			}
		})
	})
}

// A quick fix gets a token and no worktree; a caller's own --progress-token with --cwd is taken as it is: no login check, no token
// asked, no --report.
func TestAQuickFixMakesNoWorktreeAndACallersOwnTokenIsLeftToItsCaller(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		fix, _ := session.ForQuickFix("ABC-12", "words")
		p := newPrep(t, goos)
		if err := p.start(fix, "claude", "", ""); err != nil {
			t.Fatal(err)
		}
		if p.ran("worktree list") || p.ran("plan new") || len(p.tokens.jobs) != 1 || !strings.HasPrefix(p.tokens.jobs[0], "factory-abc-12-") ||
			!strings.Contains(p.line(t), p.clone) || !strings.Contains(p.line(t), "eport") {
			t.Errorf("jobs %v, line %s", p.tokens.jobs, p.line(t))
		}
		own := newPrep(t, goos, rule{"CLAUDE_CODE_OAUTH_TOKEN", "", 1}, rule{"has ", "missing\n", 0})
		file := map[bool]string{true: `C:\tokens\own.json`, false: "/tokens/own.json"}[own.w.windows()]
		if err := own.start(plan(t, "p1"), "pi", p.clone, file); err != nil {
			t.Fatal(err)
		}
		if line := own.line(t); len(own.tokens.jobs) != 0 || own.ran("worktree list") || own.ran("has pi") || strings.Contains(strings.ToLower(line), "-report") || !strings.Contains(line, file) {
			t.Errorf("jobs %v, line %s", own.tokens.jobs, line)
		}
	})
}

// Claim 6 and the done-when's one line: with no token made (the broker refused, or no [report] table) the session starts with one
// line; a failed upload shows no part of the token, and leaves no half file.
func TestNoTokenGivesOneLineAndAStartedSessionAndAFailedUploadShowsNoPartOfIt(t *testing.T) {
	eachSystem(t, func(t *testing.T, goos string) {
		noReports := func(t *testing.T, p *prep) {
			t.Helper()
			notes := 0
			for _, s := range p.said {
				if strings.HasPrefix(s, "note: no progress token was made") {
					notes++
				}
			}
			line := p.line(t)
			if notes != 1 || strings.Contains(strings.ToLower(line), "-report") || strings.Contains(line, "progress-token") || strings.Contains(line, "ProgressToken") {
				t.Errorf("said %q, line %s", p.said, line)
			}
			p.w.noCanary(p.said...)
		}
		p := newPrep(t, goos)
		p.tokens.err = errors.New("token: refused: the kind is not one this broker serves")
		if err := p.start(plan(t, "p1"), "claude", p.clone, ""); err != nil {
			t.Fatal(err)
		}
		noReports(t, p)
		p = newPrep(t, goos)
		p.w.cfg.Report = nil
		if err := p.start(plan(t, "p1"), "claude", p.clone, ""); err != nil {
			t.Fatal(err)
		}
		noReports(t, p)
		if len(p.tokens.jobs) != 0 {
			t.Errorf("a token was asked for with no [report]: %v", p.tokens.jobs)
		}
		// The upload fails and the target's answer echoes what it was sent.
		p = newPrep(t, goos)
		echo := `{"token":"` + progressCanary + `","ts_auth_key":"` + tsKeyCanary + `"} cannot write`
		p.rules(rule{"tokens", echo, 1})
		if err := p.start(plan(t, "p1"), "claude", p.clone, ""); err != nil {
			t.Fatal(err)
		}
		noReports(t, p)
		if !p.ran("rm -f") && !p.ran("Remove-Item") {
			t.Error("the half-written token file was left")
		}
	})
}

// Claim 7: two launches of one plan have different jobs and token files, and a plan name too long for a job id still gives a valid one.
func TestTwoLaunchesOfOnePlanHaveDifferentJobsAndALongNameStillGivesAValidJob(t *testing.T) {
	long := "fomo-1234-" + strings.Repeat("a-very-long-plan-name-", 5)
	p := newPrep(t, config.Linux)
	for _, name := range []string{"p1", "p1", long, long} {
		p.rules(rule{"worktree list", p.porcelain(name), 0})
		p.w.exists[p.tree], p.w.exists[p.tree+"/.fomo"] = true, true
		if err := p.start(plan(t, name), "claude", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for _, job := range p.tokens.jobs {
		if !jobtoken.ValidID(job) || !strings.HasPrefix(job, "factory-") || seen[job] {
			t.Errorf("job %q is invalid or repeated", job)
		}
		seen[job] = true
	}
	files := 0
	for path := range p.w.uploads() {
		if strings.Contains(path, "/tokens/") {
			files++
		}
	}
	if len(p.tokens.jobs) != 4 || files != 4 || !strings.HasPrefix(p.tokens.jobs[0], "factory-p1-") || len(p.tokens.jobs[2]) > 64 {
		t.Errorf("jobs %v, token files %d", p.tokens.jobs, files)
	}
}
