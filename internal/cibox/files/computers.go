package files

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/stop"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// `box push` with a changed list of computers: the running server takes it, which restarts its broker. Everything that
// could make that lose work or lock someone out is refused before anything is written.

// Ready is what `ci-box computers ready` prints on a server whose release can take the list.
const Ready = "computers: ready"

const (
	holdLimit  = 4 * time.Minute
	applyLimit = 5 * time.Minute
)

// list is a list of computers to send, and what the server has.
type list struct {
	text    string
	removed []string
	// applied is that the server's apply succeeded, so it has started the landing daemon itself. After any other end the
	// release is asked for: the server may not have got as far.
	applied bool
}

func (r *run) computersCommand(verb string) string {
	return fmt.Sprintf("if [ -x %[1]s ]; then exec %[1]s computers %[3]s; fi; cd %[2]s && exec .fomo-bin/fomo ci-box computers %[3]s",
		remote.Quote(cibox.TrialProgram), remote.Quote(r.d.Box.Folders.App), verb)
}

// changedList is the list beside the box file when the server is to take it, nil when there is nothing to send. A list
// that is missing or empty while the server has one is refused: it is an old checkout's, or a mistake.
func (r *run) changedList(ctx context.Context, ip string) (*list, error) {
	file := filepath.Join(r.d.Box.Root, computers.FileName)
	local, _, err := computers.Read(file)
	if err != nil {
		return nil, failf("%v; nothing was written", err)
	}
	had, there, err := r.readIfThere(ctx, ip, cibox.ComputersCopy)
	if err != nil {
		return nil, err
	}
	server, err := computers.Parse([]byte(had))
	if err != nil {
		return nil, failf("%s on %s cannot be read: %v; nothing was written", cibox.ComputersCopy, r.name, err)
	}
	if len(local) == 0 {
		if there {
			return nil, failf("%s has a list of computers, and %s is missing or names none: bring this checkout up to date; nothing was written", r.name, file)
		}
		return nil, nil
	}
	text, err := local.Text()
	if err != nil {
		return nil, err
	}
	if there && text == had {
		r.say("the list of computers on %s is unchanged", r.name)
		return nil, nil
	}
	return &list{text: text, removed: server.Missing(local)}, nil
}

// hold refuses when the list cannot be taken now, and else makes the server start nothing new. The release it gives is
// called however the push ends.
func (r *run) hold(ctx context.Context, ip string, l *list) (release func(), err error) {
	behind, err := r.d.Behind(ctx)
	if err != nil {
		return nil, failf("cannot tell whether this checkout is behind GitHub (%v); nothing was written", err)
	}
	if behind > 0 {
		return nil, failf("this checkout is %d commits behind GitHub: pull, then push again; nothing was written", behind)
	}
	res, err := r.d.SSH.Run(ctx, ip, r.computersCommand("ready"), nil, callLimit)
	if err != nil || res.Code != 0 || !strings.Contains(res.Output, Ready) {
		return nil, failf("%s runs a release that cannot take the list of computers (or did not answer): put the new release on it first; nothing was written", r.name)
	}
	if err := r.idle(ctx, ip); err != nil {
		return nil, err
	}
	release = func() {
		if l.applied {
			return
		}
		// An interrupted push still starts the daemon again.
		res, err := r.d.SSH.Run(context.WithoutCancel(ctx), ip, r.computersCommand("release"), nil, holdLimit)
		answer := strings.TrimSpace(res.Output) // the server's own words say what to do
		if err != nil || res.Code == sshUnreached || answer == "" {
			answer = fmt.Sprintf("could not make sure the landing daemon runs: on the box, `systemctl status %s`", r.d.Box.Services.Daemon)
		}
		r.say("%s: %s", r.name, answer)
	}
	res, err = r.d.SSH.Run(ctx, ip, r.computersCommand("hold"), nil, holdLimit)
	if err != nil || res.Code != 0 {
		release()
		return nil, failf("%s could not hold new jobs back: %s; nothing was written", r.name, strings.TrimSpace(res.Output))
	}
	if err := r.idle(ctx, ip); err != nil { // one may have started before the hold
		release()
		return nil, err
	}
	for _, name := range l.removed {
		r.say("this push removes the computer %s", name)
	}
	return release, nil
}

// apply sends the list to the server, which restarts its broker with it.
func (r *run) apply(ctx context.Context, ip string, l *list) error {
	res, err := r.d.SSH.Run(ctx, ip, r.computersCommand("apply"), []byte(l.text), applyLimit)
	l.applied = err == nil && res.Code == 0
	for _, line := range strings.Split(strings.TrimSpace(res.Output), "\n") {
		if line != "" {
			r.say("%s: %s", r.name, line)
		}
	}
	if err != nil || res.Code != 0 {
		return failf("%s did not take the list of computers", r.name)
	}
	return nil
}

// idle is nil when no job with a log folder runs: a test, a review or a landing, on the server, on a product box or from
// a computer. A restart of the broker empties the log store's list of jobs, so such a job would fail part way. A dev pod
// only reports, and may run. What cannot be asked counts as running.
func (r *run) idle(ctx context.Context, ip string) error {
	box := r.d.Box
	cannot := func(what string) error {
		return failf("cannot tell whether a job runs: %s did not answer; nothing was written", what)
	}
	busy := func(what string) error {
		return failf("%s; push again when it is done; nothing was written", what)
	}
	if err := r.jobsIdle(ctx, ip, box, r.name, cannot, busy); err != nil {
		return err
	}
	res, err := r.d.SSH.Run(ctx, ip, stop.LandingNotes(box), nil, callLimit)
	if err != nil || res.Code != 0 {
		return cannot(r.name)
	}
	if strings.Contains(res.Output, stop.NotePresent) {
		return busy("a landing is under way on " + r.name)
	}
	listing := fmt.Sprintf("runuser -u %s -- %s list --json --config %s", box.Users.Daemon, box.Program("pod-pool"), remote.Quote(path.Join(box.CredsDir(), cibox.PoolConfigName)))
	res, err = r.d.SSH.Run(ctx, ip, listing, nil, callLimit)
	var reply pool.ListReply
	if err != nil || res.Code != 0 || json.Unmarshal([]byte(res.Output), &reply) != nil {
		return cannot("the pool of " + r.name)
	}
	for _, p := range reply.Pods {
		if p.Leased != nil && p.Kind != pool.KindDev {
			return busy(fmt.Sprintf("the pod %s runs a job (%s %s)", p.Name, p.Leased.Plan, p.Leased.Branch))
		}
	}
	if r.name != box.Droplet.Name { // a trial has no product box of its own: the listed names are the live ones
		return nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return cannot("Tailscale")
	}
	for _, p := range box.Central.Products {
		peer, up := st.Find(p.Box)
		if !up {
			continue
		}
		if err := r.jobsIdle(ctx, peer.IP, box.ProductBoxOf(p), p.Box, cannot, busy); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) jobsIdle(ctx context.Context, ip string, box *cibox.Box, name string, cannot, busy func(string) error) error {
	res, err := r.d.SSH.Run(ctx, ip, status.JobsCommand(box, "list"), nil, callLimit)
	var reply jobs.Reply
	if err != nil || !status.ReadReply(res.Output, &reply) || !reply.OK {
		return cannot("the job service of " + name)
	}
	for _, j := range reply.Jobs {
		if j.State == jobs.StateRunning {
			return busy("a job runs on " + name)
		}
	}
	return nil
}
