package devpod

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/logins"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

const (
	ClaudeTokenVar = "CLAUDE_CODE_OAUTH_TOKEN"
	paidKeyVar     = "OPENAI_API_KEY"
	// noDatabaseLine is pod-login's answer, with exit 0, when OpenCode has no database to write its login in.
	noDatabaseLine = "opencode: no database yet"
)

// Kept is a failure after the pod was brought up and confirmed: the pod is kept (the idle guard ends it, or `drop`), no
// session is started, and Up says where it is.
type Kept struct {
	Up  Up
	Err error
}

func (k Kept) Error() string { return k.Err.Error() }
func (k Kept) Unwrap() error { return k.Err }

// deliver is the first part of the logins, after the lease is confirmed and the pod recorded, outside the stages that
// undo the pod: the host key is pinned, Claude's token (and the paid key) go on as the model file, pod-login is placed, the
// session's own ChatGPT login is pushed, and the feed record is written. A failure here starts no session and keeps the pod.
func (b *bringing) deliver(ctx context.Context) error {
	b.stage = "delivery"
	if file := b.c.KnownHostsFile; file != "" {
		if err := PinHostKey(config.Path(file), b.grant.Pod.Address, b.grant.Pod.Port, b.grant.Pod.HostKey); err != nil {
			b.warn("warning: the pod's host key could not be pinned in %s (%v)", file, err)
		} else {
			b.pinned = config.Path(file)
		}
	}
	l := b.logins
	if !l.Set {
		return nil
	}
	b.warnings = append(b.warnings, l.Notes...)
	if err := b.modelFile(ctx); err != nil {
		if b.q.Harness == "claude" { // a Claude session without its token cannot work
			return err
		}
		b.warn("warning: %v", err)
	}
	if !l.Feeds() {
		return nil
	}
	if err := b.putTool(ctx, loginTool); err != nil {
		return b.fail("%s could not be placed: %v", loginTool, err)
	}
	if b.q.Harness != "claude" {
		if b.q.Harness == "opencode" { // its session needs the database, and the receiver never makes it
			if err := b.prepareOpenCode(ctx); err != nil {
				return b.fail("OpenCode's database could not be made (%v)", err)
			}
		}
		answer, err := b.push(ctx, b.q.Harness, l.ChatGPT)
		if err != nil {
			return b.fail("the ChatGPT login could not be put on the pod (%v)", err)
		}
		if slices.Contains(NoteLines(answer), noDatabaseLine) { // the receiver wrote nothing: the session would start without its login
			return b.fail("the ChatGPT login could not be put on the pod (%s)", noDatabaseLine)
		}
		b.storeLines(answer)
	}
	// Written after the first push, before the session starts: a session that does not start leaves the pod with its renewals.
	if err := writeFeedRecord(b.c, b.grant.Pod.Name, b.access(), b.q.Harness); err != nil {
		b.warn("warning: the pod %s has no feed record, so the Monitor will not renew its ChatGPT login (%v)", b.grant.Pod.Name, err)
	} else {
		b.deliveredFeed = true
	}
	return nil
}

// deliverOther gives the other harness its login once the session has started: OpenCode's database, and a second push. Each failure is one line and stops nothing; the Monitor's next renewal may fill it.
func (b *bringing) deliverOther(ctx context.Context) {
	l := b.logins
	if !l.Feeds() || b.q.Harness == "opencode" {
		return
	}
	b.prepareOther(ctx)
	if l.ChatGPT == "" {
		return
	}
	answer, err := b.push(ctx, "opencode", l.ChatGPT)
	if err != nil {
		b.warn("warning: the pod %s did not get its second ChatGPT login push (%v); the Monitor's next renewal may fill it", b.grant.Pod.Name, err)
		return
	}
	b.storeLines(answer)
}

// prepareOther makes OpenCode's database on a pod of another harness, where the feed record's renewals write. It runs
// whenever the record was written, so a pod kept after its session failed to start has it too.
func (b *bringing) prepareOther(ctx context.Context) {
	if err := b.prepareOpenCode(ctx); err != nil {
		b.warn("warning: the pod %s: OpenCode's database could not be made (%v); the Monitor's next renewal may fill it", b.grant.Pod.Name, err)
	}
}

// modelFile puts the model logins that are lines of the model file on the pod: Claude's token whatever the harness, and the
// paid key on the paid route. The text is the upload's input and the file is the work user's alone.
func (b *bringing) modelFile(ctx context.Context) error {
	text := ModelFileText(b.logins)
	if text == "" {
		return nil
	}
	if b.c.Session == nil || b.c.Session.ModelFile == "" {
		b.warn("warning: the project's file has no [session] model_file, so Claude's token was not put on the pod")
		return nil
	}
	return b.putSecret(ctx, Secret{File: b.c.Session.ModelFile, Value: text})
}

// ModelFileText is the lines of the model file: Claude's token and the paid key, as KEY=VALUE lines ("" when there is none).
func ModelFileText(l logins.Logins) string {
	var lines []string
	if l.Claude != "" {
		lines = append(lines, ClaudeTokenVar+"="+l.Claude)
	}
	if l.PaidKey != "" {
		lines = append(lines, paidKeyVar+"="+l.PaidKey)
	}
	return strings.Join(lines, "\n")
}

// feeder is the pod's receiver, run as the work user with the caller's key.
func (b *bringing) feeder() Feeder {
	return Feeder{Receiver: loginReceiver, Run: func(ctx context.Context, command string, stdin []byte) (string, error) {
		return b.run(ctx, AsWork, command, stdin)
	}}
}

// push is one login put on the pod through pod-login.
func (b *bringing) push(ctx context.Context, harness, token string) (string, error) {
	return b.feeder().Push(ctx, harness, token)
}

func (b *bringing) prepareOpenCode(ctx context.Context) error { return b.feeder().PrepareOpenCode(ctx) }

// storeLines says of a push the lines of the receiver that are neither a success nor the work of the store that matters.
func (b *bringing) storeLines(answer string) {
	for _, line := range NoteLines(answer) {
		b.warn("warning: the pod %s: %s", b.grant.Pod.Name, line)
	}
}

// finish is what follows a pod that is up, confirmed and recorded: the first logins, the session's start (Deps.Start), the
// other harness's logins. The pod is kept whatever fails here, so the result carries it.
func (b *bringing) finish(ctx context.Context) (Up, error) {
	p := b.grant.Pod
	up := func() Up {
		return Up{Name: p.Name, PricePerH: b.grant.PricePerH, Address: p.Address, Port: p.Port, User: b.c.WorkUser, HostKey: p.HostKey, KnownHosts: b.pinned,
			Reports: b.reportNote == "", ReportNote: b.reportNote, Package: b.pkg, Warnings: b.warnings}
	}
	err := b.deliver(ctx)
	if err == nil && b.d.Start != nil {
		if err = b.d.Start(ctx, up()); err != nil {
			err = errors.New("the session did not start: " + scrub.Text(err.Error(), b.keys...))
		}
	}
	if err != nil {
		if b.logins.Feeds() && b.q.Harness != "opencode" && b.deliveredFeed {
			b.prepareOther(ctx)
		}
		return up(), Kept{up(), err}
	}
	b.deliverOther(ctx)
	return up(), nil
}
