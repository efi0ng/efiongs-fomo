package answer

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/review/result"
)

// one is a world with a started request for the plan at head 'a' on pull request 7.
func one(t *testing.T) *world {
	w := newWorld(t)
	w.hub().startedRequest(plan, head('a'))
	return w
}

func (w *world) do() int { return w.job.Do(context.Background()) }

func file(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return string(data)
}

// The step's whole: with a fake pool and a stand-in Linear, a request ends in one cost comment and an uploaded record.
func TestARequestEndsInOneCostCommentAndAnUploadedRecord(t *testing.T) {
	w := one(t)
	w.output = "the tool says hello\n"
	if code := w.do(); code != Answered {
		t.Fatalf("status %d: %v", code, w.said)
	}
	if len(w.reviews) != 1 {
		t.Fatalf("the review ran %d times", len(w.reviews))
	}
	args := w.reviews[0].args
	if args["--head"] != head('a') || args["--branch"] != "wip/"+plan || args["--plan"] != plan || args["--asked-by"] != "daemon" {
		t.Errorf("review run was given %v", args)
	}
	costs := w.hub().costs()
	if len(costs) != 1 || !strings.Contains(costs[0], "**Review: 1 confirmed bug(s) of 2 found") || !strings.Contains(costs[0], `"head":"`+head('a')+`"`) {
		t.Fatalf("cost comments: %q", costs)
	}
	if got := w.hub().answers(); len(got) != 0 {
		t.Errorf("answered not run too: %v", got)
	}
	run := "20261219-110000-review-" + plan + "-aaaaaaa"
	if len(w.uploads) != 1 || w.uploads[0] != "catching/"+run {
		t.Fatalf("uploads %v", w.uploads)
	}
	if strings.Contains(w.uploaded["catching/"+run], "tool-output.log") {
		t.Error("the tool's output was uploaded with the record")
	}
	if !strings.Contains(file(t, filepath.Join(w.records, run, "tool-output.log")), "the tool says hello") {
		t.Error("the tool's output is not kept beside the record")
	}
	// the prompts are built from the repository's template, the plan and the steps
	prompt := w.seen[args["--prompt"]]
	for _, want := range []string{"Review wip/" + plan + ".", "Plan: The plan text.", "ACME-10 Step 1: first\n\nDo the first.\n\n+++\n\nACME-12 Step 2: second\n\nDo the second.", "Log: " + link} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Not a step") {
		t.Error("a sub-issue that is not a step is in the prompt")
	}
	if got := w.seen[args["--triage-prompt"]]; got != "Triage.\n" {
		t.Errorf("triage prompt %q", got)
	}
	if got := w.commands; len(got) != 1 || strings.Join(got[0], " ") != "/bin/progress link "+plan {
		t.Errorf("the progress command was run as %v", got)
	}
}

func TestNothingStartedMeansNothingRuns(t *testing.T) {
	w := newWorld(t)
	w.hub().post(7, session, marked().RequestText(plan, head('a'))) // asked, not started: the desk's to start
	if code := w.do(); code != NoneLeft || len(w.reviews) != 0 || len(w.posted) != 0 {
		t.Fatalf("status %d, %d runs, %d comments", code, len(w.reviews), len(w.posted))
	}
}

func TestTheOldestStartedRequestIsAnswered(t *testing.T) {
	w := newWorld(t)
	h := w.hub()
	h.open(8, "acme-9-other", head('b'))
	h.comments[8] = nil
	h.post(8, session, marked().RequestText("acme-9-other", head('b')))
	h.post(8, service, marked().StartedText(head('b')))
	h.startedRequest(plan, head('a')) // later than #8's
	w.do()
	if len(w.reviews) != 1 || w.reviews[0].args["--head"] != head('b') {
		t.Fatalf("ran %v", w.reviews)
	}
}

// Claim 1: a cap or a command a branch or a request sets has no effect: the config is the default branch's, filled.
func TestTheConfigIsTheDefaultBranchsNotTheCheckoutsNorTheRequests(t *testing.T) {
	w := newWorld(t)
	h := w.hub()
	h.post(7, session, strings.Replace(marked().RequestText(plan, head('a')), `"plan"`, `"model_cap_usd":99,"config":"/etc/passwd","plan"`, 1))
	h.post(7, service, marked().StartedText(head('a')))
	decoy := filepath.Join(w.job.Dir, "tmp", "review", "checkouts", "acme_widgets")
	must(t, os.MkdirAll(filepath.Join(decoy, ".git"), 0o755))
	must(t, os.WriteFile(filepath.Join(decoy, "review.toml"), []byte("model_cap_usd = 99\n"), 0o644))
	w.do()
	if len(w.reviews) != 1 {
		t.Fatalf("ran %d times: %v", len(w.reviews), w.said)
	}
	path := w.reviews[0].args["--config"]
	if filepath.Dir(path) == decoy || filepath.Dir(filepath.Dir(path)) == decoy {
		t.Errorf("the config is the checkout's: %s", path)
	}
	// the desk writes its own copy: the default branch's settings, the bot filled, with its own record folder
	var got, want map[string]any
	_, err := toml.Decode(w.seen[path], &got)
	must(t, err)
	_, err = toml.Decode(strings.Replace(settingsText("0.5"), "@DEV@", session, 1), &want)
	must(t, err)
	want["record_dir"] = filepath.Join(w.job.Dir, "tmp", "review", "records")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the config given to review run: %v\nwant: %v", got, want)
	}
}

// Claim 2: the request, its branch and its head are checked again just before the run.
func TestTheRequestIsCheckedAgainJustBeforeTheRun(t *testing.T) {
	for name, change := range map[string]func(*world){
		"the branch moved": func(w *world) { w.hub().pulls[0].Head.SHA = head('c') },
		"the pull closed":  func(w *world) { w.hub().pulls = nil },
		"the request is old": func(w *world) {
			w.hub().post(7, service, marked().NotRunFor(head('a'), "answered meanwhile", w.hub().comments[7][0].ID))
		},
	} {
		w := one(t)
		w.onLinear = func() { change(w); w.onLinear = nil } // while the prompts are built
		w.do()
		if len(w.reviews) != 0 {
			t.Errorf("%s: the review ran", name)
		}
	}
	w := one(t)
	w.onLinear = func() { w.hub().pulls[0].Head.SHA = head('c'); w.onLinear = nil }
	w.do()
	if got := w.hub().answers(); len(got) != 1 || got[0] != "the branch has moved to ccccccc" {
		t.Errorf("answers %q", got)
	}
}

func TestARequestForAnotherHeadIsAnsweredWithoutLookingAnythingUp(t *testing.T) {
	w := one(t)
	w.hub().pulls[0].Head.SHA = head('b')
	w.do()
	if got := w.hub().answers(); len(got) != 1 || got[0] != "the branch has moved to bbbbbbb" || len(w.reviews) != 0 || len(w.commands) != 0 {
		t.Errorf("answers %q, %d runs, %d commands", got, len(w.reviews), len(w.commands))
	}
}

// Claim 3: the request's own started note is allowed; a second note or a result refuses the run, whatever the cost.
func TestOnlyTheRequestsOwnStartedNoteIsAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		add  func(*world)
		runs int
		why  string
	}{
		"its own note":  {func(*world) {}, 1, ""},
		"a second note": {func(w *world) { w.hub().post(7, service, marked().StartedText(head('a'))) }, 0, "this head's review was already started"},
		"a result": {func(w *world) {
			w.hub().post(7, service, "x\n\n<!-- "+marker+": {\"head\":\""+head('a')+"\",\"run_id\":\"r\",\"ran\":true} -->")
		}, 0, ""},
		"another head's":     {func(w *world) { w.hub().post(7, service, marked().StartedText(head('b'))) }, 1, ""},
		"a note by a person": {func(w *world) { w.hub().post(7, "mallory", marked().StartedText(head('a'))) }, 1, ""},
	} {
		w := one(t)
		w.onLinear = func() { tc.add(w); w.onLinear = nil }
		w.do()
		if len(w.reviews) != tc.runs {
			t.Errorf("%s: the review ran %d times, want %d (%v)", name, len(w.reviews), tc.runs, w.said)
		}
		if tc.why != "" && strings.Join(w.hub().answers(), "|") != tc.why {
			t.Errorf("%s: answers %q", name, w.hub().answers())
		}
	}
}

// A result for the head from before the request is a paid run: the request, though it is new, does not get a second.
func TestAResultFromBeforeTheRequestRefusesTheRun(t *testing.T) {
	w := newWorld(t)
	w.hub().post(7, service, "x\n\n<!-- "+marker+": {\"head\":\""+head('a')+"\",\"run_id\":\"r\",\"ran\":true} -->")
	w.hub().startedRequest(plan, head('a'))
	w.do()
	if got := w.hub().answers(); len(w.reviews) != 0 || len(got) != 1 || got[0] != "this head already has a review result" {
		t.Errorf("%d runs, answers %q", len(w.reviews), got)
	}
}

// Claim 4: without a result, only exit statuses 2 and 3 mean nothing was leased: any other keeps the head from a second run.
func TestWithoutAResultOnlyTheTwoRefusalsMeanNothingWasLeased(t *testing.T) {
	for _, tc := range []struct {
		code   int
		leased bool
		why    string
	}{{2, false, reasonRefused}, {3, false, reasonRefused}, {1, true, reasonNoResult}, {0, true, reasonNoResult}, {137, true, reasonNoResult}, {-1, true, reasonNoResult}} {
		w := one(t)
		w.code, w.writes = tc.code, func(*world, map[string]string) *result.Result { return nil }
		w.hub().failPost = func(body string) error { return nil }
		w.do()
		if got := w.hub().answers(); len(got) != 1 || got[0] != tc.why {
			t.Errorf("exit %d: answers %q, want %q", tc.code, got, tc.why)
		}
		_, err := os.Stat(w.job.filesOf(head('a')).claim)
		if held := err == nil; held != tc.leased {
			t.Errorf("exit %d: the head's claim held = %v, want %v", tc.code, held, tc.leased)
		}
	}
}

func TestARunThatMayHaveLeasedAPodIsNeverStartedAgainForTheHead(t *testing.T) {
	w := one(t)
	w.code, w.writes = 137, func(*world, map[string]string) *result.Result { return nil }
	w.hub().failPost = func(string) error { return os.ErrClosed } // the answer is lost: the request stays unanswered
	w.do()
	w.hub().failPost = nil
	w.do() // the job is started again
	if len(w.reviews) != 1 {
		t.Fatalf("the review ran %d times", len(w.reviews))
	}
	if got := w.hub().answers(); len(got) != 1 || got[0] != reasonUnfinished {
		t.Errorf("answers %q", got)
	}
}

// Claim 5: a result that was written is used whatever the exit status.
func TestAResultIsUsedWhateverTheExitStatus(t *testing.T) {
	for _, code := range []int{0, 1, 3, 137, -1} {
		w := one(t)
		w.code = code
		w.do()
		if len(w.hub().costs()) != 1 || len(w.hub().answers()) != 0 || len(w.uploads) != 1 {
			t.Errorf("exit %d: %d cost comments, answers %q, %d uploads", code, len(w.hub().costs()), w.hub().answers(), len(w.uploads))
		}
	}
}

func TestARunThatDidNotRunSaysOnlyAFixedOpening(t *testing.T) {
	w := one(t)
	w.writes = func(w *world, args map[string]string) *result.Result {
		r := w.ranResult(args)
		r.Ran, r.NotRun = false, "the harness failed (exit 1): the plan says SECRET-PLAN-TEXT at /home/box/x"
		return r
	}
	w.do()
	c := w.hub().costs()
	if len(c) != 1 || !strings.HasPrefix(c[0], "**Review: not run: the harness failed (exit 1)**") || strings.Contains(c[0], "SECRET-PLAN-TEXT") {
		t.Errorf("comment %q", c)
	}
}

// Claim 6: a failed upload does not stop the comment.
func TestAFailedUploadDoesNotStopTheComment(t *testing.T) {
	w := one(t)
	w.storeErr = os.ErrDeadlineExceeded
	w.do()
	if len(w.hub().costs()) != 1 || !strings.Contains(w.everythingSaid(), "could not be uploaded") {
		t.Errorf("costs %d, said %v", len(w.hub().costs()), w.said)
	}
}

// Claim 7: the text of a comment that could not be posted is kept beside the result, with no secret in it.
func TestACommentThatCannotBePostedIsKeptBesideTheResultWithoutSecrets(t *testing.T) {
	w := one(t)
	w.writes = func(w *world, args map[string]string) *result.Result {
		r := w.ranResult(args)
		r.Model = "model-" + modelK // the tool's own scrub is not the job's
		return r
	}
	w.hub().failPost = func(body string) error {
		if strings.Contains(body, "<!-- "+marker+": ") {
			return os.ErrClosed
		}
		return nil
	}
	w.do()
	kept := file(t, w.job.filesOf(head('a')).comment)
	if !strings.Contains(kept, "<!-- "+marker+": ") || strings.Contains(kept, modelK) {
		t.Errorf("kept comment: %s", kept)
	}
	if got := w.hub().answers(); len(got) != 1 || got[0] != reasonNotPosted {
		t.Errorf("answers %q", got)
	}
}

// Claim 8: a deploy key is removed whole and line by line, and the progress link too, from the log and the record, and from
// what is said and posted.
func TestSecretsAndTheProgressLinkAreRemovedFromWhatIsSaidPostedAndKept(t *testing.T) {
	w := one(t)
	lines := strings.Split(deployKey, "\n")
	w.output = "key whole: " + deployKey + "\nthe link is " + link + "\nmodel " + modelK + "\n" + lines[1] + "\n"
	w.writes = func(w *world, args map[string]string) *result.Result {
		r := w.ranResult(args)
		r.Model = "m " + lines[2] + " " + link
		return r
	}
	w.do()
	all := w.kept()
	for _, secret := range []string{modelK, lines[1], lines[2], link, "PRIVATE-SIGNATURE-ABC"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q is in what was said, posted or kept", secret)
		}
	}
	if !strings.Contains(all, "[key removed]") {
		t.Error("nothing was removed: the test saw no secret")
	}
	if prompt := w.seen[w.reviews[0].args["--prompt"]]; !strings.Contains(prompt, link) {
		t.Error("the review's own prompt lacks the link it needs")
	}
}

// A daemon of several repositories names each one's own model key and deploy key: its review and its checkout are read with it, not with
// one handed to all of them, and it is scrubbed like any key. A key that cannot be read stops before the lease.
func TestARepositorysOwnDeployKeyGoesToItsReviewAndItsCheckout(t *testing.T) {
	w := one(t)
	own := filepath.Join(t.TempDir(), "own-key")
	must(t, os.WriteFile(own, []byte("OWN-KEY-LINE-0123456789\n"), 0o600))
	w.job.Repos[0].DeployKeyFile, w.job.Repos[0].SSHCommand = own, "ssh -i "+own
	w.job.Pass = []string{"--deploy-key-file", "/srv/a-products-key"}
	var git []string
	w.job.Git = func(_ context.Context, _ string, args ...string) (int, string) {
		git = append(git, strings.Join(args, " "))
		return 0, ""
	}
	w.job.Repos[0].ModelKeySecret = "GRANTED_KEY"
	var asked []string
	w.job.Keys = func(name string) []string {
		asked = append(asked, name)
		return nil
	}
	w.output = "the pod got OWN-KEY-LINE-0123456789\n"
	w.do()
	if len(w.reviews) != 1 || w.reviews[0].args["--deploy-key-file"] != own {
		t.Fatalf("the review was given %v (%v)", w.reviews, w.said)
	}
	if got := w.reviews[0].args["--model-key-secret"]; got != "GRANTED_KEY" || !slices.Equal(asked, []string{"GRANTED_KEY"}) {
		t.Errorf("the granted secret: the review was given %q, the scrub asked for %q", got, asked)
	}
	if !slices.Contains(git, "config core.sshCommand ssh -i "+own) {
		t.Errorf("the checkout's git: %v", git)
	}
	if strings.Contains(w.kept(), "OWN-KEY-LINE-0123456789") {
		t.Error("the repository's key is in what was said, posted or kept")
	}

	w = one(t)
	w.job.Repos[0].DeployKeyFile, w.job.Repos[0].SSHCommand = filepath.Join(t.TempDir(), "none"), "ssh -i none"
	w.do()
	if len(w.reviews) != 0 || !slices.Equal(w.hub().answers(), []string{reasonCheckout}) {
		t.Errorf("with no key: ran %v, answers %q", w.reviews, w.hub().answers())
	}

	w = one(t) // a repository granted no model key: the flag still goes, empty, so its settings name none
	w.do()
	if len(w.reviews) != 1 {
		t.Fatalf("no granted secret: %v (%v)", w.reviews, w.said)
	}
	if got, given := w.reviews[0].args["--model-key-secret"]; !given || got != "" {
		t.Errorf("no granted secret: the flag given %v as %q", given, got)
	}
}

// A central Droplet has no session bot of its own: the repository's factory.toml on its default branch fills that mark.
func TestTheSessionBotsMarkIsFilledFromTheRepositorysFactoryFile(t *testing.T) {
	w := one(t)
	h := w.hub()
	h.files["review.toml"] = strings.Replace(settingsText("0.5"), "@DEV@", "@DEV_BOT@", 1) + "[git.note]\nemail = \"@DEV_EMAIL@\"\n"
	h.files["factory.toml"] = "dev_bot = \"" + session + "\"\ndev_bot_id = 7\n"
	w.job.Marks = nil
	w.do()
	if len(w.reviews) != 1 {
		t.Fatalf("ran %d times: %v", len(w.reviews), w.said)
	}
	if got := w.seen[w.reviews[0].args["--config"]]; strings.Contains(got, "@DEV") || !strings.Contains(got, "7+"+session+"@users.noreply.github.com") {
		t.Errorf("the config given to review run:\n%s", got)
	}
}

// Claim 9: a progress log that cannot be read becomes one sentence, and the review runs.
func TestAProgressLogThatCannotBeReadIsOneSentenceAndTheReviewRuns(t *testing.T) {
	for name, set := range map[string]func(*world){
		"fails":     func(w *world) { w.progress.Code, w.progress.Stderr = 1, "boom: "+link },
		"not found": func(w *world) { w.progressOK = false },
		"garbage":   func(w *world) { w.progress.Stdout = "not a link at all" },
		"empty":     func(w *world) { w.progress.Stdout = "" },
	} {
		w := one(t)
		set(w)
		w.do()
		if len(w.reviews) != 1 {
			t.Errorf("%s: the review ran %d times (%v)", name, len(w.reviews), w.said)
			continue
		}
		prompt := w.seen[w.reviews[0].args["--prompt"]]
		line := prompt[strings.Index(prompt, "Log: ")+5:]
		line, _, _ = strings.Cut(line, "\n")
		if !strings.HasPrefix(line, "(the plan") || strings.Contains(w.kept(), link) {
			t.Errorf("%s: the log line is %q", name, line)
		}
	}
}

// Claim 10: text from the plan that looks like a template blank is not filled.
func TestPlanTextThatLooksLikeABlankIsNotFilled(t *testing.T) {
	review, _, err := buildPrompts(textPlans(`{"description":"see <branch> and <the progress log's path>","children":{"nodes":[]}}`), plan, "wip/"+plan, templates, "LOGLINE")
	must(t, err)
	if !strings.Contains(review, "Plan: see <branch> and <the progress log's path>\n") || strings.Count(review, "LOGLINE") != 1 || !strings.Contains(review, "Review wip/"+plan+".") {
		t.Errorf("review prompt:\n%s", review)
	}
}

// Claim 11: a template with a blank missing stops before the lease, and so does a template, a plan or a setting that cannot
// be read.
func TestWhatCannotBeBuiltStopsBeforeTheLeaseWithAFixedReason(t *testing.T) {
	for name, tc := range map[string]struct {
		set func(*world)
		why string
	}{
		"a blank is missing": {func(w *world) {
			w.hub().files["docs/review.md"] = strings.Replace(templates, "<each step's text and evidence plan>", "none", 1)
		}, "the repository's review template lacks <each step's text and evidence plan>"},
		"no triage template": {func(w *world) { w.hub().files["docs/review.md"] = templates[:strings.Index(templates, "## Triage")] },
			"the repository's template 'Triage prompt template' cannot be read"},
		"no template file": {func(w *world) { delete(w.hub().files, "docs/review.md") }, reasonSettings},
		"linear is down":   {func(w *world) { w.linearErr = os.ErrDeadlineExceeded }, reasonLinear},
		"settings changed": {func(w *world) {
			w.hub().files["review.toml"] = strings.Replace(settingsText("0.5"), marker, "other", 1)
		}, reasonSettings},
		"settings are junk": {func(w *world) { w.hub().files["review.toml"] = "= = =" }, ""},
		"no [model_login]": {func(w *world) {
			w.hub().files["review.toml"] = strings.Replace(settingsText("0.5"), "[model_login]\nsubject = \"models.login\"\n", "", 1)
		}, reasonNoModelLogin},
		"no [model_login] and an unreadable deploy key": {func(w *world) {
			w.hub().files["review.toml"] = strings.Replace(settingsText("0.5"), "[model_login]\nsubject = \"models.login\"\n", "", 1)
			w.job.Repos[0].DeployKeyFile = filepath.Join(w.job.Dir, "none")
		}, reasonNoModelLogin},
		"an empty [model_login]": {func(w *world) {
			w.hub().files["review.toml"] = strings.Replace(settingsText("0.5"), "subject = \"models.login\"\n", "", 1)
		}, reasonNoModelLogin},
	} {
		w := one(t)
		w.onLinear = nil
		if name == "settings changed" || name == "settings are junk" {
			// the desk's settings read comes first: only a change after it is seen here
			calls := 0
			orig := w.hub().files["review.toml"]
			w.job.Repos[0].GitHub = &flipHub{hub: w.hub(), calls: &calls, after: 2, to: tc.set, w: w, orig: orig}
		} else {
			tc.set(w)
		}
		w.do()
		if len(w.reviews) != 0 {
			t.Errorf("%s: the review ran", name)
		}
		if tc.why != "" {
			if got := w.hub().answers(); len(got) != 1 || got[0] != tc.why {
				t.Errorf("%s: answers %q, want %q", name, got, tc.why)
			}
		}
		if _, err := os.Stat(w.job.filesOf(head('a')).claim); err == nil {
			t.Errorf("%s: the head was claimed", name)
		}
	}
}

// A refusal before the lease says a fixed reason only: what the tool printed goes to the log, never to the pull request.
func TestAPublicAnswerNeverHoldsWhatTheToolSaid(t *testing.T) {
	w := one(t)
	w.code, w.output = 3, "review: refused: no model login at /home/box/.config/x (token abc)\n"
	w.writes = func(*world, map[string]string) *result.Result { return nil }
	w.do()
	for _, body := range w.posted {
		if strings.Contains(body, "/home/box") || strings.Contains(body, "token") {
			t.Errorf("the comment holds the tool's words: %s", body)
		}
	}
	if got := w.hub().answers(); len(got) != 1 || got[0] != reasonRefused {
		t.Errorf("answers %q", got)
	}
}

// A cached checkout is reused only for the repository it was made for: another origin makes it again.
func TestACachedCheckoutOfAnotherOriginIsMadeAgain(t *testing.T) {
	var calls []string
	origin := "https://example.test/acme/widgets.git"
	j := &Job{Dir: t.TempDir(), Git: func(_ context.Context, _ string, args ...string) (int, string) {
		calls = append(calls, args[0])
		return 0, origin + "\n"
	}}
	folder, err := j.originFolder(t.Context(), "acme/widgets", origin)
	if err != nil || len(calls) != 2 { // made: init, remote add
		t.Fatalf("first: %q %v %v", folder, err, calls)
	}
	must(t, os.MkdirAll(filepath.Join(folder, ".git"), 0o755))
	must(t, os.WriteFile(filepath.Join(folder, "stale"), nil, 0o644))
	calls = nil
	if _, err := j.originFolder(t.Context(), "acme/widgets", origin); err != nil || len(calls) != 1 || calls[0] != "remote" {
		t.Fatalf("the same origin is reused: %v %v", err, calls)
	}
	if _, err := os.Stat(filepath.Join(folder, "stale")); err != nil {
		t.Errorf("the reused checkout was cleared: %v", err)
	}
	calls = nil
	if _, err := j.originFolder(t.Context(), "acme/widgets", "https://example.test/other/widgets.git"); err != nil || len(calls) != 3 || calls[1] != "init" {
		t.Fatalf("another origin is made again: %v %v", err, calls)
	}
	if _, err := os.Stat(filepath.Join(folder, "stale")); err == nil {
		t.Error("the other repository's checkout was kept")
	}
}

// A result that holds a secret and cannot be cleaned is not left on the box: it is removed, the claim stays, and nothing is posted.
func TestAResultThatCannotBeCleanedOfSecretsIsRemovedAndNotKept(t *testing.T) {
	w := one(t)
	w.writes = func(w *world, args map[string]string) *result.Result {
		r := w.ranResult(args)
		r.Model = "model-" + modelK
		return r
	}
	w.afterRun = func(args map[string]string) { must(t, os.Chmod(args["--result"], 0o400)) } // the rewrite fails
	w.do()
	f := w.job.filesOf(head('a'))
	if _, err := os.Stat(f.result); err == nil {
		t.Error("the unscrubbed result is still on the box")
	}
	if _, err := os.Stat(f.claim); err != nil {
		t.Errorf("the claim is gone, so the head could run again: %v", err)
	}
	if got := w.hub().answers(); len(got) != 1 || got[0] != reasonNoResult {
		t.Errorf("answers %q: %v", got, w.said)
	}
}
