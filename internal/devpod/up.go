package devpod

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/guard"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/logins"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/rounds"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// Secret is a key (its text) and the file on the pod that holds it.
type Secret struct{ File, Value string }

// UpRequest is one pod to bring up.
type UpRequest struct {
	Plan, Harness string
	GPU, Latest   bool
	PublicKey     string // the caller's own key, for root's and the work user's authorized_keys
	Secrets       []Secret
	Origin        *pool.Origin // where the request came from, for the pod's record; nil reads "unknown"
}

// Up is a pod ready for a session.
type Up struct {
	Name       string  `json:"name"`
	PricePerH  float64 `json:"price_per_hour"`
	Address    string  `json:"address"`
	Port       int     `json:"port"`
	User       string  `json:"user"` // the work user: where the session logs in
	HostKey    string  `json:"host_key"`
	KnownHosts string  `json:"known_hosts,omitempty"` // the machine's known-hosts file the host key is pinned in, when it names one
	// Reports is whether the pod's guard reports its state; when not, ReportNote says why (the pod is up all the same).
	Reports    bool   `json:"reports"`
	ReportNote string `json:"report_note,omitempty"`
	// Package is the workflow package release placed on the pod ("" when factory.toml has no [agents] or none was placed);
	// Warnings are the lines of its install that are warnings or notes, and this tool's own when it placed nothing.
	Package  string   `json:"package,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// StageError is a failure after the grant: the pod was released with removal.
type StageError struct {
	Stage string
	Err   error
}

func (e StageError) Error() string { return "at " + e.Stage + ": " + e.Err.Error() }
func (e StageError) Unwrap() error { return e.Err }

// Bring asks the pool for a dev pod and prepares it. A failure at any stage after the grant, or an interrupt, releases
// the pod with removal and names the stage. Nothing a secret file holds is in a command, a message or an error.
func Bring(ctx context.Context, d Deps, c config.Config, q UpRequest) (Up, error) {
	keys := make([]string, len(q.Secrets))
	for i, s := range q.Secrets {
		keys[i] = s.Value
	}
	if err := precheck(c, q); err != nil {
		return Up{}, err
	}
	// The route is chosen before anything is rented: a login that is refused rents nothing.
	lg, err := logins.Resolve(ctx, c, q.Harness, d.Model)
	if err != nil {
		return Up{}, errors.New("the model login is refused: " + scrub.Text(err.Error(), keys...))
	}
	keys = append(keys, lg.Secrets()...)
	if q.Harness == "claude" && lg.Set && (c.Session == nil || c.Session.ModelFile == "") { // a target has its own model file; a pod has this one
		return Up{}, errors.New("the model login is refused: Claude's token has no place on the pod, the project's file has no [session] model_file")
	}
	plan, err := planHooked(ctx, d, c)
	if err != nil {
		return Up{}, err
	}
	keys = append(keys, plan.secrets()...)
	var last string
	in := pool.RequestIn{V: pool.ProtocolVersion, Plan: q.Plan, Branch: q.Harness, Run: "dev-" + d.Clock.Now().UTC().Format("20060102-150405"),
		Kind: pool.KindDev, CPU: !q.GPU, RefuseIfFull: true, Origin: q.Origin}
	if len(c.Repos) > 0 {
		in.Repository = cloneAddress(ctx, d, c, c.Repos[0])
	}
	reply, outcome := rounds.Ask(ctx, d.Agent, d.Clock, in, c.Wait(), 0, func(line string) { last = line })
	if outcome != rounds.Granted {
		return Up{}, errors.New(last)
	}
	b := &bringing{d: d, c: c, q: q, grant: reply, keys: keys, logins: lg, plan: plan}
	if line := pool.DefaultImageLine(in.Repository, reply); line != "" {
		b.warn("warning: %s", line)
	}
	if err := b.prepare(ctx); err != nil {
		return Up{}, b.undo(ctx, err)
	}
	return b.finish(ctx)
}

// laterSetup is what the project's own route still does of the set-up after the update: the check for claude and the
// workflow package. The hook route does both inside its set-up.
func (b *bringing) laterSetup(ctx context.Context) error {
	if b.hooked() {
		return nil
	}
	if err := b.needClaude(ctx); err != nil {
		return err
	}
	return b.agents(ctx)
}

// claudeCheck finds claude as the session's launcher would. It resolves the command rather than the name: in the Factory's
// base image /usr/local/bin/claude is a link to nothing until install-claude-code has run.
const claudeCheck = "PATH=" + ToolsDir + "/bin:$PATH; command -v claude >/dev/null"

// needClaude refuses a Claude Code session on a pod without Claude Code. It comes after everything that may install it:
// the project's set-up and --latest.
func (b *bringing) needClaude(ctx context.Context) error {
	if b.q.Harness != "claude" {
		return nil
	}
	rc, err := b.d.Dial(AsPool, b.access()).Exec(ctx, b.asWork(claudeCheck, b.limit(60)), nil, io.Discard)
	switch {
	case err != nil:
		return b.fail("the pod could not be used for the check of claude (%v)", err)
	case rc != 0:
		return b.fail("the pod has no Claude Code: run install-claude-code in the project's set-up or in its image")
	}
	return nil
}

func precheck(c config.Config, q UpRequest) error {
	switch {
	case !config.SafeName(q.Plan):
		return errors.New("the plan must be a plain name")
	case !config.Known(q.Harness):
		return fmt.Errorf("the harness is one of %s", strings.Join(config.Harnesses, ", "))
	case q.Latest && c.Commands.Update[q.Harness] == "":
		return fmt.Errorf("--latest needs commands.update.%s in the project's file", q.Harness)
	}
	for _, s := range q.Secrets {
		if scrub.Clean(s.Value) == "" {
			return errors.New("a secret file's key is empty")
		}
	}
	return nil
}

type bringing struct {
	d     Deps
	c     config.Config
	q     UpRequest
	grant pool.Reply
	keys  []string
	stage string
	// reportNote is why the pod will not report; "" when it will.
	reportNote    string
	pkg           string
	warnings      []string
	logins        logins.Logins
	deliveredFeed bool      // the feed record was written
	pinned        string    // the known-hosts file the host key was pinned in
	plan          hookPlan  // the hook route's clones, known before renting
	hookRepos     []string  // the clones whose factory.toml has a [hooks] table
	deadline      time.Time // the hook route's set-up stage ends here
}

func (b *bringing) access() Access {
	p := b.grant.Pod
	return Access{Address: p.Address, Port: p.Port, User: p.User, HostKey: p.HostKey}
}

// fail is an error of the current stage, with no secret in it.
func (b *bringing) fail(format string, args ...any) error {
	return StageError{b.stage, errors.New(scrub.Text(fmt.Sprintf(format, args...), b.keys...))}
}

func (b *bringing) prepare(ctx context.Context) error {
	if b.grant.Kind != pool.KindDev || b.grant.CPU == b.q.GPU {
		b.stage = "grant"
		return b.fail("the pool granted a %s pod that is not the dev pod %s asked for (an older pool?)", kindOf(b.grant), sortOf(!b.q.GPU))
	}
	steps := []struct {
		name string
		run  func(context.Context) error
	}{{"login", b.login}, {"keys", b.keysStage}, {"secrets", b.secrets}, {"set-up", b.setup}, {"update", b.update}, {"set-up", b.laterSetup}, {"hooks", b.hooksOn}, {"usage", b.usage}, {"report", b.report}, {"guard", b.guard}, {"confirm", b.confirm}, {"record", b.record}}
	for _, s := range steps {
		b.stage = s.name
		if err := s.run(ctx); err != nil {
			return err
		}
	}
	return nil
}

func kindOf(r pool.Reply) string {
	return sortOf(r.CPU) + " " + orDefault(r.Kind, "review")
}

func sortOf(cpu bool) string {
	if cpu {
		return "CPU"
	}
	return "graphics-card"
}

func orDefault(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// confirm sends the one renew that extends a dev lease from its first period to the cap. It comes last, once the guard
// runs: an `up` that dies without a chance to release leaves a lease nobody confirmed, which ends after the first period
// and takes the pod with it.
func (b *bringing) confirm(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	r, err := b.d.Agent.Renew(ctx, pool.LeaseIn{V: pool.ProtocolVersion, Lease: b.grant.Lease})
	switch {
	case err != nil:
		return b.fail("the lease was not confirmed (%v)", err)
	case !r.OK:
		return b.fail("the lease was not confirmed (%s)", r.Error)
	}
	return nil
}

func (b *bringing) login(ctx context.Context) error {
	if !b.access().Usable() {
		return b.fail("the pool gave no address or host key for the pod, so it cannot be reached safely")
	}
	_, err := b.root(ctx, "true", nil)
	return b.wrap(err, "the pod does not take the pool's key")
}

func (b *bringing) wrap(err error, what string) error {
	if err == nil {
		return nil
	}
	return b.fail("%s (%v)", what, err)
}

// root runs a command as root with the pool's key, and says what it printed when it fails.
func (b *bringing) root(ctx context.Context, command string, stdin []byte) (string, error) {
	return b.run(ctx, AsPool, command, stdin)
}

func (b *bringing) run(ctx context.Context, role Role, command string, stdin []byte) (string, error) {
	var out bytes.Buffer
	rc, err := b.d.Dial(role, b.access()).Exec(ctx, command, stdin, &out)
	switch {
	case err != nil:
		return out.String(), err
	case rc != 0:
		return out.String(), fmt.Errorf("exit %d: %s", rc, tailLines(out.String(), 20))
	}
	return out.String(), nil
}

// keysStage puts the caller's key on root and on the work user. The key comes in as the command's input.
func (b *bringing) keysStage(ctx context.Context) error {
	script := `u=` + podssh.Quote(b.c.WorkUser) + `; key=$(cat) && home=$(getent passwd "$u" | cut -d: -f6) && [ -n "$home" ] || { echo "no user $u on the pod"; exit 1; }
for dir in /root "$home"; do
  mkdir -p "$dir/.ssh" && chmod 700 "$dir/.ssh" && printf '%s\n' "$key" >>"$dir/.ssh/authorized_keys" && chmod 600 "$dir/.ssh/authorized_keys" || exit 1
done
chown -R "$u": "$home/.ssh"`
	_, err := b.root(ctx, "sh -c "+podssh.Quote(script), []byte(b.q.PublicKey+"\n"))
	return b.wrap(err, "the caller's key was not put on the pod")
}

// asWork is a script as one command for a root login: as the work user, in its home, within seconds, its errors in its output.
func (b *bringing) asWork(script string, seconds int) string {
	inner := fmt.Sprintf(`cd "$HOME" && timeout -s INT %d bash -c %s 2>&1`, seconds, podssh.Quote(script))
	return podssh.AsUser(b.c.WorkUser, "bash -c "+podssh.Quote(inner))
}

func (b *bringing) setup(ctx context.Context) error {
	if b.hooked() {
		return b.hookedSetup(ctx)
	}
	_, err := b.command(ctx, "the set-up", b.c.Commands.Setup, b.c.SetupSeconds)
	return err
}

// update is the stage of the project's own route; the hook route runs the update inside its set-up.
func (b *bringing) update(ctx context.Context) error {
	if b.hooked() {
		return nil
	}
	return b.runUpdate(ctx)
}

// runUpdate brings the session's harness to the pinned version, or, with --latest, runs the project's update command.
func (b *bringing) runUpdate(ctx context.Context) error {
	if !b.q.Latest {
		return b.pinHarness(ctx)
	}
	_, err := b.command(ctx, "the update", b.c.Commands.Update[b.q.Harness], b.limit(b.c.UpdateSeconds))
	return err
}

// command runs one of the project's commands as the work user; a failure shows its output, scrubbed.
func (b *bringing) command(ctx context.Context, what, script string, seconds int) (string, error) {
	var out bytes.Buffer
	rc, err := b.d.Dial(AsPool, b.access()).Exec(ctx, b.asWork(script, seconds), nil, &out)
	switch {
	case err != nil:
		return "", b.fail("the pod could not be used for %s (%v)", what, err)
	case rc == 124:
		return "", b.fail("%s ran past %d s:\n%s", what, seconds, tailLines(out.String(), 20))
	case rc != 0:
		return "", b.fail("%s failed (exit %d):\n%s", what, rc, tailLines(out.String(), 20))
	}
	return out.String(), nil
}

// secrets uploads each secret file, before the set-up, which may need one (to clone a private repository): the text travels as the upload's input, and the file is the work user's alone.
func (b *bringing) secrets(ctx context.Context) error {
	for _, s := range b.q.Secrets {
		if err := b.putSecret(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// putSecret makes one secret file on the pod: its folder (the work user's), the text as the upload's input, then the file's owner and mode.
// putSecret makes one secret file on the pod: its folder, the text as the upload's input, then its owner and mode.
func (b *bringing) putSecret(ctx context.Context, s Secret) error {
	pod := b.d.Dial(AsPool, b.access())
	file, user := podssh.Quote(s.File), podssh.Quote(b.c.WorkUser)
	folder := podssh.Quote(path.Dir(s.File))
	// made by the work user, so every folder it creates is the work user's
	if _, err := b.root(ctx, podssh.AsUser(b.c.WorkUser, "sh -c "+podssh.Quote("[ -d "+folder+" ] || { mkdir -p "+folder+" && chmod 700 "+folder+"; }")), nil); err != nil {
		return b.fail("the folder of a secret file could not be made (%v)", err)
	}
	if err := pod.Upload(ctx, s.File, []byte(s.Value+"\n")); err != nil {
		return b.fail("a secret file could not be uploaded (%v)", err)
	}
	if _, err := b.root(ctx, "chown "+user+" "+file+" && chmod 600 "+file, nil); err != nil {
		return b.fail("a secret file could not be handed over (%v)", err)
	}
	return nil
}

// report puts the pod's job token where only root can read it: in a folder of mode 700 that is made before the token is
// written, so the session's user never has a moment to read it. Whatever goes wrong here, the pod is up and the caller is
// told it will not report: a pod that works is worth more than one that is seen.
func (b *bringing) report(ctx context.Context) error {
	if b.c.Report == nil || b.d.Tokens == nil {
		b.reportNote = "the project file has no [report]"
		return nil
	}
	data, err := b.d.Tokens.Token(ctx, b.c.Report.Kind, b.grant.Pod.Name)
	if err != nil {
		b.reportNote = scrub.Text(err.Error())
		return nil
	}
	folder, file := podssh.Quote(guard.ReportDir), podssh.Quote(guard.JobFile)
	if _, err := b.root(ctx, "umask 077 && mkdir -p "+folder+" && chmod 700 "+folder, nil); err != nil {
		b.reportNote = "the token's folder could not be made on the pod"
		return nil
	}
	if err := b.d.Dial(AsPool, b.access()).Upload(ctx, guard.JobFile, data); err != nil {
		b.reportNote = "the token could not be put on the pod"
		return nil
	}
	if _, err := b.root(ctx, "chmod 600 "+file, nil); err != nil {
		b.reportNote = "the token could not be put on the pod"
	}
	return nil
}

func (b *bringing) guard(ctx context.Context) error {
	pod := b.d.Dial(AsPool, b.access())
	for path, text := range map[string]string{guard.GuardPath: guard.GuardScript(), guard.LookPath: guard.LookScript(), guard.ReportPath: guard.ReportScript()} {
		if err := pod.Upload(ctx, path, []byte(text)); err != nil {
			return b.fail("the guard could not be uploaded (%v)", err)
		}
	}
	s := guard.Settings{Idle: b.c.Idle(), WorkUser: b.c.WorkUser, Repos: b.c.Repos, Ignore: b.c.IdleIgnore, IgnoreChildren: b.c.IdleIgnoreChildren}
	if b.c.Report != nil && b.reportNote == "" {
		s.Cistore, s.Status, s.Usage = b.c.Report.CistorePath(), b.c.Report.Status, b.c.Report.Usage
		if p := b.c.Progress; p != nil {
			s.Spool, s.Gitleaks = p.Spool, p.Gitleaks
		}
		if n := b.c.NeedsYou; n != nil {
			s.NeedsYou = &guard.NeedsYou{Binary: n.BinaryPath(), File: n.File, Every: time.Duration(n.EverySeconds) * time.Second,
				Timeout: time.Duration(n.TimeoutSeconds) * time.Second, Keep: time.Duration(n.KeepHours) * time.Hour}
		}
	}
	_, err := b.root(ctx, s.InstallCommand(), nil)
	if err != nil {
		return b.fail("the guard could not be started (%v)", err)
	}
	return nil
}

// record keeps where the pod is, for a `drop` that finds the pool silent.
func (b *bringing) record(context.Context) error {
	if err := b.d.State.Save(b.grant.Pod.Name, b.access()); err != nil {
		return b.fail("the pod's record could not be kept (%v)", err)
	}
	return nil
}

// undo releases the pod with removal, whatever stopped the work (an interrupt too), and says so with the cause.
func (b *bringing) undo(ctx context.Context, cause error) error {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	rel, err := b.d.Agent.Release(rctx, pool.LeaseIn{V: pool.ProtocolVersion, Lease: b.grant.Lease, Remove: true})
	if err == nil && !rel.OK {
		err = errors.New(rel.Error)
	}
	if ctx.Err() != nil {
		cause = StageError{b.stage, errors.New("interrupted")}
	}
	b.d.State.Delete(b.grant.Pod.Name)
	if err != nil {
		return fmt.Errorf("%w; the pod %s could not be removed (%v): it is still running and ends at the pool's cap on its age", cause, b.grant.Pod.Name, err)
	}
	return fmt.Errorf("%w; the pod %s was removed", cause, b.grant.Pod.Name)
}
