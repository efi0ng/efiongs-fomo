package devpod

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

const (
	pushSeconds    = 90
	prepareSeconds = 180
	claudeTokenVar = "CLAUDE_CODE_OAUTH_TOKEN"
	paidKeyVar     = "OPENAI_API_KEY"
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
		if err := pinHostKey(config.Path(file), b.grant.Pod.Address, b.grant.Pod.Port, b.grant.Pod.HostKey); err != nil {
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
		b.storeLines(answer)
	}
	// Written after the first push, before the session starts: a session that does not start leaves the pod with its renewals.
	if err := writeFeedRecord(b.c, b.grant.Pod.Name, b.access(), b.q.Harness); err != nil {
		b.warn("warning: the pod %s has no feed record, so the Monitor will not renew its ChatGPT login (%v)", b.grant.Pod.Name, err)
	}
	return nil
}

// deliverOther gives the other harness its login once the session has started: OpenCode's database, and a second push (the
// receiver fills both stores). Each failure is one line and stops nothing; the Monitor's next renewal may fill it.
func (b *bringing) deliverOther(ctx context.Context) {
	l := b.logins
	if !l.Feeds() || b.q.Harness == "opencode" {
		return
	}
	if err := b.prepareOpenCode(ctx); err != nil {
		b.warn("warning: the pod %s: OpenCode's database could not be made (%v); the Monitor's next renewal may fill it", b.grant.Pod.Name, err)
	}
	if l.ChatGPT == "" {
		return
	}
	answer, err := b.push(ctx, "pi", l.ChatGPT)
	if err != nil {
		b.warn("warning: the pod %s did not get its second ChatGPT login push (%v); the Monitor's next renewal may fill it", b.grant.Pod.Name, err)
		return
	}
	b.storeLines(answer)
}

// modelFile puts the model logins that are lines of the model file on the pod: Claude's token whatever the harness, and the
// paid key on the paid route. The text is the upload's input and the file is the work user's alone.
func (b *bringing) modelFile(ctx context.Context) error {
	l := b.logins
	var lines []string
	if l.Claude != "" {
		lines = append(lines, claudeTokenVar+"="+l.Claude)
	}
	if l.PaidKey != "" {
		lines = append(lines, paidKeyVar+"="+l.PaidKey)
	}
	if len(lines) == 0 {
		return nil
	}
	if b.c.Session == nil || b.c.Session.ModelFile == "" {
		b.warn("warning: the project's file has no [session] model_file, so Claude's token was not put on the pod")
		return nil
	}
	return b.putSecret(ctx, Secret{File: b.c.Session.ModelFile, Value: strings.Join(lines, "\n")})
}

// push is one login put on the pod through pod-login, as the work user with the caller's key: the payload is the command's
// input, never its text.
func (b *bringing) push(ctx context.Context, harness, token string) (string, error) {
	data, err := json.Marshal(map[string]string{"harness": harness, "access": token})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, pushSeconds*time.Second)
	defer cancel()
	return b.run(ctx, AsWork, loginReceiver, append(data, '\n'))
}

func (b *bringing) prepareOpenCode(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, prepareSeconds*time.Second)
	defer cancel()
	_, err := b.run(ctx, AsWork, loginReceiver+" prepare-opencode", nil)
	return err
}

// storeLines says of a push the lines of the receiver that are neither a success nor the work of the store that matters.
func (b *bringing) storeLines(answer string) {
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ": written") || strings.HasSuffix(line, ": updated") || strings.HasSuffix(line, ": created") {
			continue
		}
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
		return up(), Kept{up(), err}
	}
	b.deliverOther(ctx)
	return up(), nil
}
