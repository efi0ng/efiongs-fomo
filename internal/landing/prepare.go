package landing

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Stopped is a run that ended before any pod was asked for, in plain words. Outcome is "stopped", or "merge_conflict"
// for a branch that does not merge cleanly (with the Conflicts).
type Stopped struct {
	Outcome   string
	Reason    string
	Conflicts []string
}

func (s *Stopped) Error() string { return s.Reason }

func stopped(format string, args ...any) *Stopped {
	return &Stopped{Outcome: "stopped", Reason: fmt.Sprintf(format, args...)}
}

// Prepared is what a run is built on: the commits it tests, what they need tested, the one file a pod is given and
// the most the run may spend. Prepare and PrepareSuite return it or a *Stopped.
type Prepared struct {
	Request     Request
	Work        string // the job's clone, at the pinned head
	Head, Base  string // exactly the commits tested; a suite run has the target's head for both
	Merge       string // the trial merge commit, "" when none was built (a suite run, or a failed merge)
	StartScript string
	Scope       Scope
	Cap         float64
	Once        map[string]string // the settings this run alone was given
	Key         []byte            // the checked deploy key
	Tree        string            // the tree of what is tested: the trial merge's, or the head's for a suite; "" when unknown
}

// Prepare is a pull request's run: the key is checked before anything is cloned, the one-run settings are taken, the
// clone is at exactly the pinned head, the base exists, the merge is clean, and the scope and the start script come
// from the trial merge. The error is a *Stopped.
func (e Env) Prepare(ctx context.Context, req Request) (Prepared, error) {
	p := Prepared{Request: req, Work: filepath.Join(e.Dir, CloneName), Head: req.Head, Base: req.Base}
	key, err := VerifiedKey(e.Settings)
	if err != nil {
		return p, &Stopped{Outcome: "stopped", Reason: err.Error()}
	}
	p.Key = key
	if p.Once, err = TakeOnce(e.Dir); err != nil {
		return p, stopped("the one-run settings could not be read: %v", err)
	}
	if err := e.EnsureClone(ctx, p.Work); err != nil {
		return p, stopped("%v", err)
	}
	if problem := e.CheckoutHead(ctx, p.Work, req.Branch, req.Target, req.Head); problem != "" {
		return p, &Stopped{Outcome: "stopped", Reason: problem}
	}
	if code, _ := e.git(ctx, p.Work, "cat-file", "-e", req.Base+"^{commit}"); code != 0 {
		return p, stopped("the base %s is not in %s on origin", req.Base[:7], req.Target)
	}
	_, conflicts, err := e.MergeTree(ctx, p.Work, req.Base, req.Head)
	if err != nil {
		return p, stopped("%v", err)
	}
	if len(conflicts) > 0 {
		p.Scope = e.WorkOutScope(ctx, p.Work, req.Branch, req.Base, req.Head).Scope // full, with git's reason: the document says it
		return p, &Stopped{Outcome: "merge_conflict", Conflicts: conflicts, Reason: conflictWords(conflicts, req.Base, req.Branch)}
	}
	m := e.WorkOutScope(ctx, p.Work, req.Branch, req.Base, req.Head)
	p.Merge, p.StartScript, p.Scope = m.Merge, m.StartScript, m.Scope
	if p.Scope.Key != None && p.Scope.Uncovered == "" && e.IsStaticOnly(ctx, p.Work, req.Head, req.Base) {
		p.Scope = Scope{Key: StaticOnly, Static: true, Pod: p.Scope.Pod}
	}
	if p.Merge != "" {
		p.Tree = e.treeOf(ctx, p.Work, p.Merge)
	}
	if err := e.finish(ctx, &p, false); err != nil {
		return p, err
	}
	return p, nil
}

// PrepareSuite is the whole suite of the target's head, in a clone of its own. It reads no one-run settings: only a
// pull request's run does.
func (e Env) PrepareSuite(ctx context.Context, target string) (Prepared, error) {
	return e.PrepareCommit(ctx, target, "")
}

// PrepareCommit is PrepareSuite of one commit of the target, "" for its head. It rents the pod the host's full_run_pod
// names when a commit is asked for.
func (e Env) PrepareCommit(ctx context.Context, target, commit string) (Prepared, error) {
	p := Prepared{Work: filepath.Join(e.Dir, SuiteCloneName), Scope: Scope{Key: Full, Static: true}}
	key, err := VerifiedKey(e.Settings)
	if err != nil {
		return p, &Stopped{Outcome: "stopped", Reason: err.Error()}
	}
	p.Key = key
	if err := e.EnsureClone(ctx, p.Work); err != nil {
		return p, stopped("%v", err)
	}
	head, err := e.FetchTarget(ctx, p.Work, target)
	if err != nil {
		return p, stopped("%v", err)
	}
	if commit != "" {
		switch on, err := IsAncestor(ctx, e.git, p.Work, commit, head); {
		case err != nil:
			return p, stopped("%v", err)
		case !on:
			return p, stopped("the commit %s is not on %s", commit, target)
		}
		head, p.Scope.Pod = commit, e.Settings.FullRunPod
	}
	if problem := e.CheckoutHead(ctx, p.Work, target, target, head); problem != "" {
		return p, &Stopped{Outcome: "stopped", Reason: problem}
	}
	p.Head, p.Base, p.Request = head, head, Request{Target: target, Branch: target, Head: head, Base: head}
	p.Tree = e.treeOf(ctx, p.Work, head)
	if p.StartScript = e.readScript(ctx, p.Work, head); p.StartScript == "" {
		p.StartScript = e.releaseScript()
	}
	if err := e.finish(ctx, &p, true); err != nil {
		return p, err
	}
	return p, nil
}

// treeOf is the tree of the commit, "" when git cannot say.
func (e Env) treeOf(ctx context.Context, work, commit string) string {
	if code, tree := e.git(ctx, work, "rev-parse", "--verify", "-q", commit+"^{tree}"); code == 0 {
		return tree
	}
	return ""
}

// finish is the part both runs share when a pod will be asked for: the project's own look before it, then the cap.
func (e Env) finish(ctx context.Context, p *Prepared, suite bool) error {
	if p.Scope.Key == None { // nothing is rented, so there is nothing to cap
		return nil
	}
	if p.StartScript == "" {
		return stopped("no start script could be read from %s", e.Settings.StartScript)
	}
	spend := e.NewSpend(p.Request.Target)
	var err error
	if suite { // its own cap, which no setting changes
		p.Cap, err = spend.Within(ctx, e.Settings.SuiteSpend)
	} else {
		setting, ok := p.Once[e.Settings.SpendKey]
		if !ok {
			setting, _ = e.lookup(e.Settings.SpendKey)
		}
		p.Cap, err = spend.Take(ctx, setting)
	}
	if err != nil {
		return err
	}
	if reason := e.beforePod(ctx); reason != "" {
		return &Stopped{Outcome: "stopped", Reason: reason}
	}
	return nil
}

// beforePod runs the project's own check of what a pod needs. Exit 1 stops the run with its words; any other end is
// only said, since a check that could not run proves nothing.
func (e Env) beforePod(ctx context.Context) string {
	if len(e.Settings.BeforePod) == 0 {
		return ""
	}
	done := e.Run(ctx, Command{Argv: e.Settings.BeforePod, Dir: e.Release, Env: e.Environ, Timeout: seconds(e.Settings.Limits.Command)})
	switch {
	case done.Err == nil && done.Code == 0:
		return ""
	case done.Err == nil && done.Code == 1:
		if reason := strings.Join(strings.Fields(done.Stdout+" "+done.Stderr), " "); reason != "" {
			return reason
		}
		return "before_pod refused the run and gave no reason"
	}
	e.Say(fmt.Sprintf("before_pod could not say (%s)", orElse(done.Err, fmt.Sprintf("exit status %d", done.Code))))
	return ""
}

func orElse(err error, text string) string {
	if err != nil {
		return err.Error()
	}
	return text
}

func conflictWords(files []string, base, branch string) string {
	lines := []string{fmt.Sprintf("%s does not merge cleanly into %s; conflicts in:", branch, base)}
	for _, f := range files {
		lines = append(lines, "  "+f)
	}
	lines = append(lines, fmt.Sprintf("Merge %s into the branch, submit it again and approve the new head. Nothing was pushed, rented or run.", base))
	return strings.Join(lines, "\n")
}
