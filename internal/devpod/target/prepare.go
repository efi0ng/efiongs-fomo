package target

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// planNewLimit is how long the clone's `plan new` may take: it fetches and copies files.
const planNewLimit = 15 * time.Minute

// cleanupLimit bounds a best-effort cleanup run (it outlives a cancelled launch, so a stalled ssh must not hold the tab).
const cleanupLimit = 20 * time.Second

// jobPrefix and the job id's room: `factory-<name>-<hex time>` within the broker's 64 characters.
const (
	jobPrefix = "factory-"
	maxJobID  = 64
	tokenDir  = "tokens"
	// tokenLife is the longest a job token lives (the broker's limit): a token file older than this is of no use to anyone.
	tokenLife = 12 * time.Hour
)

// checkLogin refuses a harness whose login is not on the target: what `target login` would have put there. A project with no
// [model_login], or a caller's own progress token (the caller starts its session as it does today), is not checked.
func (q SessionRequest) checkLogin(ctx context.Context) error {
	if q.Config.ModelLogin == nil || q.ProgressToken != "" {
		return nil
	}
	ok, err := q.hasLogin(ctx)
	if err != nil {
		return fmt.Errorf("the target %s could not be asked whether the %s login is on it (%v)", q.Target.Name, q.Harness, hostKeyWords(err, q.Target.Name))
	}
	if !ok {
		return fmt.Errorf("the target %s has no %s login: run `dev-pod target login --target %s --harness %s` first (nothing was made)", q.Target.Name, q.Harness, q.Target.Name, q.Harness)
	}
	return nil
}

// hasLogin reads the answer from where the login is kept: Claude's token line in the model file, and for the others pod-login's
// own yes-or-no, which looks at the harness's store (an older pod-login without the command answers with its usage: missing).
// No value is read out.
func (q SessionRequest) hasLogin(ctx context.Context) (bool, error) {
	r := q.Remote
	if q.Harness == "claude" {
		file, pattern := r.Join(ModelFileName), "^"+devpod.ClaudeTokenVar+"=."
		script := "grep -q " + podssh.Quote(pattern) + " " + podssh.Quote(file) + " 2>/dev/null"
		if q.Target.Windows() {
			script = "if ((Test-Path -LiteralPath " + psQuote(file) + ") -and (Select-String -LiteralPath " + psQuote(file) + " -Pattern " + psQuote(pattern) + " -Quiet)) { exit 0 } else { exit 3 }"
		}
		rc, err := r.Stream(ctx, script, nil, io.Discard)
		return rc == 0 && err == nil, err
	}
	program := r.Join("bin", loginTool)
	if q.Target.Windows() {
		program += ".exe"
	}
	var out bytes.Buffer
	rc, err := r.Exec(ctx, r.ReceiverLine(program, "has", q.Harness), nil, &out)
	return err == nil && rc == 0 && strings.TrimSpace(out.String()) == "present", err
}

// worktree is the folder of the plan's worktree in the clone: the one git lists for wip/<plan>, else the one the clone's own
// `plan new` makes. A listed worktree whose folder is gone is refused. It says one line.
func (q SessionRequest) worktree(ctx context.Context, l layout, clone string) (string, error) {
	plan := q.Task.Name()
	listed, err := q.listedWorktree(ctx, l, clone, plan)
	if err != nil {
		return "", err
	}
	if listed != "" {
		if ok, err := q.Remote.Exists(ctx, listed); err != nil {
			return "", fmt.Errorf("the target %s could not be asked whether the worktree %s is there (%v)", q.Target.Name, listed, hostKeyWords(err, q.Target.Name))
		} else if !ok {
			return "", fmt.Errorf("git lists the plan's worktree %s in the clone %s but its folder is gone: run `git -C %s worktree prune` there, then start again (nothing was made)", listed, clone, clone)
		}
		if !q.Target.PathOK(listed) {
			return "", fmt.Errorf("the plan's worktree %q is not an absolute plain path on the target", listed)
		}
		q.Say("worktree: carrying on in " + listed)
		return listed, nil
	}
	tree, err := q.planNew(ctx, l, clone, plan)
	if err != nil {
		return "", err
	}
	q.Say("worktree: made " + tree)
	return tree, nil
}

func (q SessionRequest) listedWorktree(ctx context.Context, l layout, clone, plan string) (string, error) {
	script := l.pathLines() + "\ngit -C " + l.quote(clone) + " worktree list --porcelain"
	if l.win() {
		script += "\nexit $LASTEXITCODE"
	}
	var out bytes.Buffer
	rc, err := q.Remote.Stream(ctx, script, nil, &out)
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit %d: %s", rc, tail(out.String()))
	}
	if err != nil {
		return "", fmt.Errorf("the worktrees of the clone %s could not be listed (%v)", clone, hostKeyWords(err, q.Target.Name))
	}
	dir := ""
	for _, line := range strings.Split(strings.ReplaceAll(out.String(), "\r", ""), "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = q.nativePath(strings.TrimPrefix(line, "worktree "))
		case line == "branch refs/heads/wip/"+plan:
			return dir, nil
		}
	}
	return "", nil
}

// nativePath is a path as the target's own tools write it: git prints a Windows path with forward slashes.
func (q SessionRequest) nativePath(p string) string {
	if q.Target.Windows() {
		return strings.ReplaceAll(strings.TrimSpace(p), "/", `\`)
	}
	return strings.TrimSpace(p)
}

// planNew runs the clone's `fomo plan new <plan>` and returns the worktree it printed. A refusal is its own words.
func (q SessionRequest) planNew(ctx context.Context, l layout, clone, plan string) (string, error) {
	r := q.Remote
	script := l.pathLines() + "\ncd " + podssh.Quote(clone) + " && " + podssh.Quote(l.join(l.join(clone, ".fomo-bin"), "fomo")) + " plan new " + podssh.Quote(plan)
	if l.win() {
		script = l.pathLines() + "\nSet-Location -LiteralPath " + psQuote(clone) + "\n& " + psQuote(l.join(l.join(clone, ".fomo-bin"), "fomo.exe")) + " plan new " + psQuote(plan) + "\nexit $LASTEXITCODE"
	}
	ctx, cancel := context.WithTimeout(ctx, planNewLimit)
	defer cancel()
	var out bytes.Buffer
	rc, err := r.Stream(ctx, script, nil, &out)
	words := strings.TrimSpace(strings.ReplaceAll(out.String(), "\r", ""))
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("`plan new %s` in the clone %s did not finish in %d minutes", plan, clone, int(planNewLimit.Minutes()))
	case err != nil:
		return "", fmt.Errorf("`plan new %s` could not be run in the clone %s (%v)", plan, clone, hostKeyWords(err, q.Target.Name))
	case rc != 0:
		return "", fmt.Errorf("the plan's worktree could not be made: `plan new %s` in the clone %s said:\n%s", plan, clone, words)
	}
	lines := strings.Split(words, "\n")
	for i := len(lines) - 1; i >= 0; i-- { // the path is on stdout; notes ("carrying on from ...") come on stderr, in the same stream
		if p := q.nativePath(lines[i]); q.Target.PathOK(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("`plan new %s` in the clone %s printed no worktree path:\n%s", plan, clone, words)
}

// ensurePackage places the workflow package in a worktree that has no .fomo, as `target setup` does in a clone. A worktree with
// neither .fomo nor an [agents] table could not start the launcher: refused.
func (q SessionRequest) ensurePackage(ctx context.Context, l layout, tree string) error {
	has, err := q.Remote.Exists(ctx, l.join(tree, ".fomo"))
	if err != nil {
		return fmt.Errorf("the target %s could not be asked whether %s has the workflow package (%v)", q.Target.Name, tree, hostKeyWords(err, q.Target.Name))
	}
	if has {
		return nil
	}
	table, err := placeAgents(ctx, l, tree, "worktree", q.Say, q.Say)
	if err != nil {
		return err
	}
	if !table {
		return fmt.Errorf("the worktree %s has no .fomo folder and its factory.toml has no [agents] table, so the launcher could not start there (the worktree stays)", tree)
	}
	return nil
}

// progressToken is the file the launcher exports as FOMO_PROGRESS_TOKEN_FILE, and whether the Factory made it (so the launcher
// reports with it). The caller's own token is used as it is. With none made, one line says why and the session starts.
func (q SessionRequest) progressToken(ctx context.Context) (file string, made bool) {
	if q.ProgressToken != "" {
		return q.ProgressToken, false
	}
	if q.Tokens == nil || q.Config.Report == nil {
		q.Say("note: no progress token was made: the settings have no [report] table, so this session's model use is not reported")
		return "", false
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	job := jobID(q.Task.Name(), now())
	data, err := q.Tokens.Token(ctx, q.Config.Report.Kind, job)
	if err != nil {
		q.Say("note: no progress token was made (" + err.Error() + "), so this session's model use is not reported")
		return "", false
	}
	file = q.Remote.Join(tokenDir, job+".json")
	if err := q.Remote.Upload(ctx, file, data); err != nil {
		q.Say("note: no progress token was made (it could not be put on the target: " + scrub.Text(err.Error(), tokenSecrets(data)...) + "), so this session's model use is not reported")
		q.removeFile(ctx, file)
		return "", false
	}
	q.pruneTokens(ctx)
	return file, true
}

// pruneTokens is a best-effort delete of the Factory's token files that the launcher never deleted (its tab was closed, or its
// ssh ended, first) and that are older than a token lives. A younger file may be one another running session reads.
func (q SessionRequest) pruneTokens(ctx context.Context) {
	dir := q.Remote.Join(tokenDir)
	script := "find " + podssh.Quote(dir) + " -maxdepth 1 -type f -name " + podssh.Quote(jobPrefix+"*.json") + " -mmin +" + strconv.Itoa(int(tokenLife.Minutes())) + " -exec rm -f {} + 2>/dev/null; true"
	if q.Target.Windows() {
		script = "Get-ChildItem -LiteralPath " + psQuote(dir) + " -Filter " + psQuote(jobPrefix+"*.json") + " -File -ErrorAction SilentlyContinue | " +
			"Where-Object { $_.LastWriteTimeUtc -lt [DateTime]::UtcNow.AddHours(-" + strconv.Itoa(int(tokenLife.Hours())) + ") } | Remove-Item -Force -ErrorAction SilentlyContinue"
	}
	q.cleanup(ctx, script)
}

// tokenSecrets are the texts of a token file that no message may hold: the whole file and each value of it.
func tokenSecrets(data []byte) []string {
	secrets := []string{string(data)}
	var f jobtoken.File
	if json.Unmarshal(data, &f) == nil {
		secrets = append(secrets, f.Token, f.TSAuthKey)
	}
	return secrets
}

// removeFile is a best-effort delete of a half-written file.
func (q SessionRequest) removeFile(ctx context.Context, file string) {
	script := "rm -f " + podssh.Quote(file)
	if q.Target.Windows() {
		script = "Remove-Item -LiteralPath " + psQuote(file) + " -Force -ErrorAction SilentlyContinue"
	}
	q.cleanup(ctx, script)
}

// jobID is `factory-<name>-<hex time>`, a broker job id (jobtoken.ValidID): a name too long for it is cut, and the time (to the
// nanosecond) keeps two launches of one plan apart, since serve gives one token for one job id.
func jobID(name string, now time.Time) string {
	stamp := strconv.FormatInt(now.UnixNano(), 16)
	room := maxJobID - len(jobPrefix) - 1 - len(stamp)
	name = strings.ToLower(name)
	if len(name) > room {
		name = name[:room]
	}
	return jobPrefix + strings.TrimRight(name, "-") + "-" + stamp
}

// toolLayout is the layout the target's pinned folders come from, for the scripts that need its path.
func (q SessionRequest) toolLayout() (layout, error) {
	tools, err := pins.All()
	if err != nil {
		return layout{}, err
	}
	return layout{q.Remote, tools}, nil
}

// cleanup runs a best-effort script, past a cancelled ctx but for cleanupLimit at most; its failure is silent.
func (q SessionRequest) cleanup(ctx context.Context, script string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
	defer cancel()
	_, _ = q.Remote.Run(ctx, script, nil)
}
