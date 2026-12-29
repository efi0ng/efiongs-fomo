package mapcaretaker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// Forge is the part of GitHub a submit uses, as the App: its commit identity, a push, and a pull request that asks no one
// to review it and turns nothing on.
type Forge interface {
	CommitIdentity(ctx context.Context) (name, email string, err error)
	PushRefs(ctx context.Context, checkout string, atomic bool, refs ...githubapp.RefPush) (string, error)
	OpenPR(ctx context.Context, branch, base, title, body string, draft bool) (*githubapp.PR, error)
}

// Options is one submit: the clone, the card, what the two passes said, and where to put the answer.
type Options struct {
	Root     string
	Settings Settings
	Card     string // the card's file name
	// FirstFinal and SecondFinal are the passes' last messages, "" for a pass that gave none; SecondEnd is how the second
	// pass ended (the review session's word), "" when there was no second pass.
	FirstFinal, SecondFinal, SecondEnd string
	StateFile                          string // the judgement the prompt command saved
	OutDir                             string // where a trial's text goes, and the decisions file is written
	MapCheck                           string // the map-check program
	Base                               string // the branch the pull request is for
	Head                               string // the commit the pod was started at, "" when not known
	Model                              string
	Trial                              bool
	Forge                              Forge // nil for a trial: nothing is looked up, pushed or opened
	Now                                func() time.Time
}

// trialAuthor is a trial's local commit: plainly no App's.
var trialAuthor = [2]string{"map-caretaker-trial", "map-caretaker-trial@users.noreply.github.com"}

// Submit judges the passes' work in the clone and, when something was finished, commits it on a new branch and
// publishes it. The result says what happened; a returned error is a run that could not tell.
func Submit(ctx context.Context, o Options) (Result, error) {
	s, cardPath := o.Settings, o.Settings.CardPath(o.Card)
	// The branch carries the time: a rerun the same day must not push to the branch of the pull request it replaces, whose deletion is best effort.
	r := Result{Cards: []string{cardPath}, Branch: s.BranchPrefix + o.Now().UTC().Format("2006-01-02-150405"), Model: o.Model}
	end := func(status, cause, reason string) (Result, error) {
		r.Status, r.Cause, r.Reason = status, cause, reason
		return r, nil
	}
	head, err := gitOut(o.Root, "rev-parse", "HEAD")
	if err != nil {
		return end(StatusStopped, CauseJudge, err.Error())
	}
	if head = strings.TrimSpace(head); o.Head != "" && head != o.Head {
		return end(StatusStopped, CauseHead, fmt.Sprintf("the clone's head moved from %.7s to %.7s: a pass committed or reset", o.Head, head))
	}
	pass, touched, err := Rejudge(o.Root, s, o.Card, o.FirstFinal, o.StateFile)
	if err != nil {
		return end(StatusFailed, CauseJudge, err.Error())
	}
	if len(pass.Stop) > 0 {
		return end(StatusStopped, CauseGuard, "the diff is not just the named card: "+strings.Join(pass.Stop, "; "))
	}
	f := prFacts{card: cardPath, pass: pass, newCards: pass.NewCards, report: NewGrammar(s.CardDir).Parse(o.FirstFinal, cardPath)}
	if len(touched) > 0 {
		f.left = append(f.left, LeftOut{"second pass", "it changed " + strings.Join(touched, ", ") + ": none of it is used"})
	}
	if !pass.Reviewed() {
		f.left = append(f.left, LeftOut{"card", pass.Unfinished})
	}
	if err := f.readTexts(o.Root); err != nil {
		return end(StatusFailed, CauseJudge, err.Error())
	}
	before := f.first
	if err := f.applyInvariants(o, cardPath, len(touched) > 0); err != nil {
		return end(StatusFailed, CauseJudge, err.Error())
	}
	if err := f.keepWithinWords(o, before); err != nil {
		return end(StatusFailed, CauseJudge, err.Error())
	}
	if why, err := f.settleChecks(o, before); err != nil {
		return end(StatusFailed, CauseJudge, err.Error())
	} else if why != "" {
		return end(StatusStopped, CauseChecks, why)
	}
	r.LeftOut = f.left
	return f.finish(ctx, o, &r)
}

// readTexts reads the card at the head, as the first pass left it, and the diff between them.
func (f *prFacts) readTexts(root string) error {
	var err error
	if f.old, err = gitOut(root, "show", "HEAD:"+f.card); err != nil {
		return err
	}
	text, ok := readFile(root, f.card)
	if !ok {
		return fmt.Errorf("%s is not a file of the clone", f.card)
	}
	f.first = text
	f.diff, err = gitOut(root, "diff", "-U0", "HEAD", "--", f.card)
	return err
}

// applyInvariants applies the second pass's decisions to the card. A list is marked judged only when every line was
// decided and every decision held; a line whose decision fails stays as it was.
func (f *prFacts) applyInvariants(o Options, cardPath string, discarded bool) error {
	var noPrinciples error
	if o.Settings.PrinciplesFile != "" {
		_, noPrinciples = principlesText(o.Root, o.Settings)
	}
	switch {
	case discarded && o.SecondEnd == "ended":
		f.invWhy = "the second pass changed files, which were discarded: its decisions were taken on that text"
	case o.SecondEnd == "" || o.SecondEnd == "skipped":
		return nil
	case noPrinciples != nil:
		// The list waits and the first pass's edit still lands. The prompt command failed for this, which the second
		// pass's end does not say.
		f.invWhy = noPrinciples.Error()
	case o.SecondEnd != "ended":
		f.invWhy = "the second pass ended: " + o.SecondEnd
	case strings.TrimSpace(o.SecondFinal) == "":
		f.invWhy = "the second pass left no final message"
	default:
		file := filepath.Join(o.OutDir, "invariant-decisions.txt")
		if err := os.WriteFile(file, []byte(o.SecondFinal), 0o644); err != nil {
			return err
		}
		inv, err := ApplyInvariants(o.Root, o.Settings, o.MapCheck, o.Card, file)
		if err != nil {
			return err
		}
		f.inv, f.judged = inv, inv.Judged
		if !inv.Judged {
			f.invWhy = orElse(inv.Note, fmt.Sprintf("%d rule(s) stay as they were: their decisions failed their checks", inv.Stayed))
		}
	}
	if f.invWhy != "" {
		f.left = append(f.left, LeftOut{"invariants", f.invWhy})
	}
	return nil
}

// keepWithinWords drops the invariant edit when it left the card or a new card over the word limit: the first pass's
// count was taken before the invariants were rewritten.
func (f *prFacts) keepWithinWords(o Options, before string) error {
	if !f.judged && len(f.inv.Entries) == 0 {
		return nil
	}
	paths := append([]string{f.card}, f.newCards...)
	counts, err := Counts(o.Root, o.Settings, paths)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if c := counts[p]; c.Over() {
			return f.dropInvariants(o, before, fmt.Sprintf("the invariant edit left %s over the word limit (%d body words; the limit is %d)", p, c.Words, c.Limit))
		}
	}
	return nil
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// settleChecks runs the project's checks and, while one fails, drops what may have caused it: first the invariant edit,
// then the split (with the card's edit it came with), then the card's edit. It returns why the audit must stop when a
// check still fails with nothing left, "" when they pass. before is the card as the first pass left it.
func (f *prFacts) settleChecks(o Options, before string) (string, error) {
	s := o.Settings
	for _, rung := range []func(why string) error{
		func(why string) error { return f.dropInvariants(o, before, why) },
		func(why string) error { return f.dropSplit(o, why) },
		func(why string) error { return f.dropCard(o, why) },
	} {
		name, out, err := runChecks(o.Root, s.Checks)
		if err != nil {
			return "", err
		}
		if name == "" {
			f.checks = checkNames(s.Checks)
			return "", nil
		}
		if err := rung(fmt.Sprintf("the check %s failed: %s", name, out)); err != nil {
			return "", err
		}
	}
	name, out, err := runChecks(o.Root, s.Checks)
	if err != nil || name == "" {
		f.checks = checkNames(s.Checks)
		return "", err
	}
	return fmt.Sprintf("the check %s fails with nothing of the audit left: %s", name, out), nil
}

func checkNames(checks []ProjectCheck) []string {
	names := make([]string, len(checks))
	for i, c := range checks {
		names[i] = c.Name
	}
	return names
}

// runChecks runs each check in order and names the first that fails, with the end of its output.
func runChecks(root string, checks []ProjectCheck) (name, output string, err error) {
	for _, c := range checks {
		out, code, runErr := shell(root, c.Command)
		if runErr != nil {
			return "", "", fmt.Errorf("check %s could not run: %w", c.Name, runErr)
		}
		if code != 0 {
			return c.Name, tail(out, 300), nil
		}
	}
	return "", "", nil
}

func (f *prFacts) dropInvariants(o Options, before, why string) error {
	if !f.judged && len(f.inv.Entries) == 0 {
		return nil
	}
	f.judged, f.inv, f.invWhy = false, Invariants{}, why
	f.left = append(f.left, LeftOut{"invariants", why})
	return os.WriteFile(filepath.Join(o.Root, filepath.FromSlash(f.card)), []byte(before), 0o644)
}

func (f *prFacts) dropSplit(o Options, why string) error {
	if len(f.newCards) == 0 {
		return nil
	}
	return f.undo(o, why)
}

func (f *prFacts) dropCard(o Options, why string) error {
	if !f.pass.Reviewed() || f.diff == "" {
		return nil
	}
	return f.undo(o, why)
}

// undo puts the card, with its split, back to the audited head.
func (f *prFacts) undo(o Options, why string) error {
	f.pass.Unfinished, f.diff = why, ""
	f.left = append(f.left, LeftOut{"card", why})
	err := Restore(o.Root, o.Settings, o.Card, f.newCards)
	f.newCards, f.pass.NewCards = nil, nil
	f.first = f.old
	return err
}

// finish commits what was finished and publishes it.
func (f *prFacts) finish(ctx context.Context, o Options, r *Result) (Result, error) {
	fail := func(status, cause, reason string) (Result, error) {
		r.Status, r.Cause, r.Reason = status, cause, reason
		return *r, nil
	}
	if !f.pass.Reviewed() && !f.judged {
		// the daemon files the card's issue from Dropped, and skips the card until it closes
		r.Dropped = []string{f.card}
		return fail(StatusStopped, CauseNothing, "no card was reviewed in full and no invariant list was judged: "+leftWhy(f.left))
	}
	author := trialAuthor
	if !o.Trial {
		name, email, err := o.Forge.CommitIdentity(ctx)
		if err != nil {
			return fail(StatusFailed, CauseIdentity, "the commit author could not be looked up as the App: "+err.Error())
		}
		author = [2]string{name, email}
	}
	paths := append([]string{f.card}, f.newCards...)
	if len(f.newCards) > 0 {
		paths = append(paths, o.Settings.IndexPath())
	}
	identity := []string{"GIT_AUTHOR_NAME=" + author[0], "GIT_AUTHOR_EMAIL=" + author[1], "GIT_COMMITTER_NAME=" + author[0], "GIT_COMMITTER_EMAIL=" + author[1]}
	for _, step := range [][]string{
		{"switch", "-c", r.Branch},
		append([]string{"add", "--"}, paths...),
		{"-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", f.message()},
	} {
		if _, err := gitEnv(o.Root, identity, step...); err != nil {
			return fail(StatusFailed, CauseGit, err.Error())
		}
	}
	commit, err := gitOut(o.Root, "rev-parse", "HEAD")
	if err != nil {
		return fail(StatusFailed, CauseGit, err.Error())
	}
	names, err := gitOut(o.Root, "diff", "--name-only", "HEAD~1", "HEAD")
	if err != nil {
		return fail(StatusFailed, CauseGit, err.Error())
	}
	f.fill(r, strings.TrimSpace(commit), strings.Fields(names))
	diff, err := gitOut(o.Root, "diff", "-U0", "HEAD~1", "HEAD")
	if err != nil {
		return fail(StatusFailed, CauseGit, err.Error())
	}
	r.Counts.LinesAdded, r.Counts.LinesRemoved = changedLines(diff)
	if o.Trial {
		r.Status = StatusTrial
		return *r, writeTrial(o.OutDir, diff, f)
	}
	if _, err := o.Forge.PushRefs(ctx, o.Root, false, githubapp.RefPush{Src: "HEAD", Dst: "refs/heads/" + r.Branch}); err != nil {
		return fail(StatusFailed, CausePublish, "committed on "+r.Branch+", not pushed: "+err.Error())
	}
	pr, err := o.Forge.OpenPR(ctx, r.Branch, o.Base, f.title(), f.body(), false)
	if err != nil {
		return fail(StatusFailed, CausePublish, "pushed "+r.Branch+", no pull request opened: "+err.Error())
	}
	r.Status, r.PR, r.URL = StatusPR, pr.Number, pr.HTMLURL
	return *r, nil
}

// fill puts what was finished into the result.
func (f *prFacts) fill(r *Result, commit string, changed []string) {
	r.Changed = changed
	r.Head, r.NewCards = commit, f.newCards
	if f.pass.Reviewed() {
		r.Reviewed = []string{f.card}
	} else {
		r.Dropped = []string{f.card}
	}
	if f.judged {
		r.Judged = []string{f.card}
	}
	r.Counts.InvariantsRemoved, r.Counts.InvariantsRewritten, r.Counts.InvariantsStayed = f.inv.Removed, f.inv.Rewritten, f.inv.Stayed
}

func leftWhy(left []LeftOut) string {
	var parts []string
	for _, l := range left {
		parts = append(parts, l.What+": "+l.Why)
	}
	return strings.Join(parts, "; ")
}

// writeTrial puts what a trial would push in dir: the diff, the commit message and the pull request's title and text.
func writeTrial(dir, diff string, f *prFacts) error {
	if dir == "" {
		return errors.New("a trial needs a folder for its text")
	}
	for name, text := range map[string]string{
		"trial.diff": diff, "trial-commit.txt": f.message(), "trial-pr.md": f.title() + "\n\n" + f.body(),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}
