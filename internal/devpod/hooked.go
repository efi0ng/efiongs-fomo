package devpod

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Runner runs a script as one machine's user with the given input and returns what it printed; a nonzero exit is an error.
// It has the shape of target.Runner, so the clone and the git sign-in of an account's set-up are the pod's too.
type Runner interface {
	Run(ctx context.Context, script string, stdin []byte) (string, error)
}

// PodSetup is what the hook route needs from the account's set-up, given by the caller because internal/devpod/target imports
// this package. Every field is needed on that route.
type PodSetup struct {
	// Origin is the "owner/name" of the caller's own origin for the repository, "" when it has none for it.
	Origin func(ctx context.Context, repo string) string
	// Token is a read-only token for one repository ("owner/name"), made on the caller's side; "" is an anonymous clone.
	Token func(ctx context.Context, address string) (string, error)
	// Clone makes the full clone of address in dir and says what it did. The token reaches it as its input alone.
	Clone func(ctx context.Context, run Runner, address, dir, token string) (string, error)
	// SignIn writes the work user's git sign-in for the clones.
	SignIn func(ctx context.Context, run Runner, clones []string) ([]string, error)
}

// hooked is whether the pod is set up by the products' setup hooks: the project's file has no [commands] setup.
func (b *bringing) hooked() bool { return b.c.Commands.Setup == "" }

// hookPlan is what the hook route knows before anything is rented: each clone's address and its token.
type hookPlan struct {
	addresses map[string]string // repos path -> owner/name
	tokens    map[string]string // owner/name -> token
}

// planHooked refuses what can be known before renting on the hook route, and makes the tokens for the first clones. It is
// nothing for a project with [commands] setup. A pod never reads a [[targets]] entry: the addresses are the project's clone_from
// or the caller's own origin.
func planHooked(ctx context.Context, d Deps, c config.Config) (hookPlan, error) {
	p := hookPlan{addresses: map[string]string{}, tokens: map[string]string{}}
	if c.Commands.Setup != "" {
		return p, nil
	}
	if d.PodSetup == nil {
		return p, errors.New("this build cannot clone and set up a pod: the project's file has no [commands] setup")
	}
	home := "/home/" + c.WorkUser
	for _, repo := range c.Repos {
		if parent := path.Dir(repo); parent == "/" || parent == home || strings.HasPrefix(home, parent+"/") {
			return p, fmt.Errorf("repos: %s is directly in the work user's home folder (or above it), which holds the logins; a clone sits one level deeper, such as %s/work/%s", repo, home, path.Base(repo))
		}
		name := path.Base(repo)
		addr := cloneAddress(ctx, d, c, repo)
		if addr == "" {
			return p, fmt.Errorf("the clone of %s has no known address: give clone_from for %s in the project's file (nothing was rented)", repo, name)
		}
		p.addresses[repo] = addr
		if _, done := p.tokens[addr]; done || d.PodSetup.Token == nil {
			continue
		}
		token, err := d.PodSetup.Token(ctx, addr)
		if err != nil {
			return p, fmt.Errorf("the clone of %s: %v (nothing was rented)", repo, err)
		}
		p.tokens[addr] = token
	}
	return p, nil
}

// cloneAddress is the "owner/name" of the clone at repo, a path on the pod: the project's clone_from, else the caller's own
// origin of the repository of that name; "" when neither says.
func cloneAddress(ctx context.Context, d Deps, c config.Config, repo string) string {
	name := path.Base(repo)
	if addr := c.CloneFrom[name]; addr != "" || d.PodSetup == nil || d.PodSetup.Origin == nil {
		return addr
	}
	return d.PodSetup.Origin(ctx, name)
}

// secrets are the tokens, which no message may hold.
func (p hookPlan) secrets() []string {
	var out []string
	for _, t := range p.tokens {
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// workRun is the pod's work user as a Runner, within what is left of the stage's time.
type workRun struct{ b *bringing }

func (w workRun) Run(ctx context.Context, script string, stdin []byte) (string, error) {
	secs, err := w.b.remaining()
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	rc, err := w.b.d.Dial(AsPool, w.b.access()).Exec(ctx, w.b.asWork(script, secs), stdin, &out)
	switch {
	case err != nil:
		return out.String(), err
	case rc != 0:
		return out.String(), fmt.Errorf("exit %d: %s", rc, tailLines(out.String(), 20))
	}
	return out.String(), nil
}

// remaining is the whole seconds of the set-up stage that are left (at least 1), or an error once it is spent.
func (b *bringing) remaining() (int, error) {
	left := time.Until(b.deadline)
	if left <= 0 {
		return 0, fmt.Errorf("the set-up ran past %d s", b.c.SetupSeconds)
	}
	return int((left + time.Second - 1) / time.Second), nil
}

// limit is secs, or what is left of the stage's time when that is less (secs alone on the project's own route).
func (b *bringing) limit(secs int) int {
	if !b.hooked() {
		return secs
	}
	if left, err := b.remaining(); err == nil && left < secs {
		return left
	}
	return secs
}

// hookedSetup is the set-up stage of a project with no [commands] setup, all within setup_seconds: the clones, the harness's update, the
// workflow package, the git sign-in, the harness settings, then each clone's setup hook, in the order of repos, as the work user.
func (b *bringing) hookedSetup(ctx context.Context) error {
	limit := time.Duration(b.c.SetupSeconds) * time.Second
	b.deadline = time.Now().Add(limit)
	sctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := b.hookedSteps(sctx)
	if err != nil && ctx.Err() == nil && sctx.Err() != nil {
		return b.fail("the set-up ran past %d s", b.c.SetupSeconds)
	}
	return err
}

func (b *bringing) hookedSteps(ctx context.Context) error {
	run, ps := workRun{b}, b.d.PodSetup
	for _, repo := range b.c.Repos {
		addr := b.plan.addresses[repo]
		if _, err := ps.Clone(ctx, run, addr, repo, b.plan.tokens[addr]); err != nil {
			return b.fail("the clone of %s failed (%v)", repo, err)
		}
	}
	if err := b.runUpdate(ctx); err != nil {
		return err
	}
	if err := b.agents(ctx); err != nil {
		return err
	}
	if _, err := ps.SignIn(ctx, run, b.c.Repos); err != nil {
		return b.fail("the git sign-in failed (%v)", err)
	}
	args := "settings --temp /tmp"
	for _, repo := range b.c.Repos {
		args += " --clone " + podssh.Quote(repo)
	}
	if _, err := b.command(ctx, "the harness settings", agentsTool+" "+args, b.limit(agentsSeconds)); err != nil {
		return err
	}
	for _, repo := range b.c.Repos {
		if _, err := b.command(ctx, "the setup hook of "+repo, hookScript(repo), b.limit(b.c.SetupSeconds)); err != nil {
			return err
		}
	}
	return b.needClaude(ctx)
}

// hookScript runs the clone's setup hook as a process of its own, in the clone, with no input and FOMO_PLACE=pod. A clone that
// declares none is no failure.
func hookScript(dir string) string {
	return `cd ` + podssh.Quote(dir) + ` || exit 1
cmd=$(` + agentsTool + ` hook setup --config ` + podssh.Quote(dir+"/factory.toml") + `) || { echo 'the setup hook could not be read' >&2; exit 1; }
[ -n "$cmd" ] || exit 0
FOMO_PLACE=pod; export FOMO_PLACE
exec sh -c "$cmd" </dev/null`
}
