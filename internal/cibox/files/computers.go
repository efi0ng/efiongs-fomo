package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// `box push` with a changed list of computers: the running server takes it, which restarts its broker. The server does the
// holding, the asking about its own jobs and the undoing in one process of its own (setup.ApplyComputers), so a push that
// loses its connection leaves nothing held. What only this computer can know is asked here: what GitHub has, and the
// product boxes' jobs.

// Upstream is what the default branch of the box file's repository has on GitHub.
type Upstream struct {
	// Behind is how many commits this checkout is behind it.
	Behind int
	// List is its computers.toml beside the box file; Listed is whether it has one.
	List   string
	Listed bool
}

// Ready is what `ci-box computers ready` prints on a server whose release can take the list.
const Ready = "computers: ready"

const applyLimit = 10 * time.Minute

// list is a list of computers to send, and what the server has.
type list struct {
	text, had string
	removed   []string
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
	up, err := r.d.Upstream(ctx)
	if err != nil {
		return nil, failf("cannot tell what GitHub has (%v); nothing was written", err)
	}
	if up.Behind > 0 {
		return nil, failf("this checkout is %d commits behind GitHub: pull, then push again; nothing was written", up.Behind)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, failf("%s cannot be read; nothing was written", file)
	}
	text := cibox.LF(string(data))
	if !up.Listed || text != cibox.LF(up.List) {
		return nil, failf("%s is not the one on the default branch on GitHub: commit it there, then push again; nothing was written", file)
	}
	if there && text == had {
		r.say("the list of computers on %s is unchanged", r.name)
		return nil, nil
	}
	return &list{text: text, had: had, removed: server.Missing(local)}, nil
}

// canTake refuses when the server cannot take a list, or a job runs on a product box. The server asks about its own.
func (r *run) canTake(ctx context.Context, ip string) error {
	res, err := r.d.SSH.Run(ctx, ip, r.d.Box.ComputersLine("ready"), nil, callLimit)
	if err == nil && res.Code == cibox.PushBusy {
		return r.another()
	}
	if err != nil || res.Code != 0 || !strings.Contains(res.Output, Ready) {
		return failf("%s runs a release that cannot take the list of computers (or did not answer): put the new release on it first; nothing was written", r.name)
	}
	box := r.d.Box
	if r.name != box.Droplet.Name { // a trial has no product box of its own: the listed names are the live ones
		return nil
	}
	st, err := r.d.Tailnet.Status(ctx)
	if err != nil {
		return failed("cannot tell whether a job runs: Tailscale did not answer; nothing was written")
	}
	for _, p := range box.Central.Products {
		peer, up := st.Find(p.Box)
		if !up {
			if names := st.Online(p.Box); len(names) > 0 {
				return failf("cannot tell which of %s is %s, so whether a job runs there; nothing was written", strings.Join(names, ", "), p.Box)
			}
			continue
		}
		res, err := r.d.SSH.Run(ctx, peer.IP, status.JobsCommand(box.ProductBoxOf(p), "list"), nil, callLimit)
		var reply jobs.Reply
		if err != nil || !status.ReadReply(res.Output, &reply) || !reply.OK {
			return failf("cannot tell whether a job runs: the job service of %s did not answer; nothing was written", p.Box)
		}
		for _, j := range reply.Jobs {
			if j.State == jobs.StateRunning {
				return failf("a job runs on %s; push again when it is done; nothing was written", p.Box)
			}
		}
	}
	return nil
}

func (r *run) another() error {
	return failf("another push is under way on %s; nothing was written", r.name)
}

// apply sends the list to the server, which restarts its broker with it. The list is in effect only when it says so.
func (r *run) apply(ctx context.Context, ip string, l *list) error {
	for _, name := range l.removed {
		r.say("this push removes the computer %s", name)
	}
	verb := fmt.Sprintf("apply %s %s", cibox.Digest([]byte(l.had)), cibox.Digest([]byte(l.text)))
	res, err := r.d.SSH.Run(ctx, ip, r.d.Box.ComputersLine(verb), []byte(l.text), applyLimit)
	if err == nil && res.Code == cibox.PushBusy {
		return r.another()
	}
	r.saidBy(res.Output)
	if err == nil && res.Code == 0 {
		return nil
	}
	// The server ends its own hold. Asked once more in case it was killed: while it still runs, the lock refuses this.
	release, rerr := r.d.SSH.Run(context.WithoutCancel(ctx), ip, r.d.Box.ComputersLine("release"), nil, callLimit)
	if rerr == nil && release.Code != cibox.PushBusy {
		r.saidBy(release.Output)
	}
	if err != nil || res.Code == sshUnreached || res.Code < 0 {
		return failf("lost %s while it took the list of computers, so whether the list is in effect is not known: run `box push` again, which says if it is", r.name)
	}
	return failf("%s did not take the list of computers", r.name)
}

// saidBy says the server's own lines, which say what to do.
func (r *run) saidBy(output string) {
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line != "" {
			r.say("%s: %s", r.name, line)
		}
	}
}
