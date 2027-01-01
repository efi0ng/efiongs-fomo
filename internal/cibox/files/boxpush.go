package files

import (
	"context"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// PushBox is `ci-box box push`: it sends this computer's box file to the central Droplet, only over the copy it just read.
// A box with no copy is not a central Droplet and is given none: the file would change what its set-up does. To a live
// one it then sends each repository's deploy key, which the file may newly name, and each product box that is up its
// own; to a serving trial its own keys only, as the product boxes of the file's names are the live ones. A push that is
// refused sends no key: every key is read before the box file is written, and none is sent until that write went ahead.
// A changed list of computers goes to the server with it (computers.go).
func PushBox(ctx context.Context, d Deps, name string) error {
	r := &run{d: d, name: name}
	return r.finish(r.pushBox(ctx))
}

func (r *run) pushBox(ctx context.Context) error {
	ip, err := r.locate(ctx)
	if err != nil {
		return err
	}
	before, there, err := r.readIfThere(ctx, ip, cibox.BoxCopy)
	if err != nil {
		return err
	}
	text := r.d.Box.Central.Text
	if !there {
		return failf("%s has no box file, so it is not a central Droplet (`ci-box start` puts it there); nothing was written", r.name)
	}
	live := r.name == r.d.Box.Droplet.Name
	send := live || r.d.Serving // a plain trial box is given no key
	var keys [][]byte
	if send {
		if keys, err = r.deployKeys(); err != nil {
			return err
		}
	}
	computers, err := r.changedList(ctx, ip)
	if err != nil {
		return err
	}
	if computers != nil {
		// First, so that a refusal comes before anything is written.
		if err := r.canTake(ctx, ip); err != nil {
			return err
		}
		if err := r.apply(ctx, ip, computers); err != nil {
			return err
		}
	}
	err = r.pushFiles(ctx, ip, before, text, live, send, keys)
	if err != nil && computers != nil {
		return failf("%s. The list of computers IS in effect on %s: its broker was restarted with it. Run `box push` again for the rest",
			strings.TrimSuffix(strings.TrimSuffix(err.Error(), "; nothing was changed"), ". Run `box push` again for the rest"), r.name)
	}
	return err
}

// pushFiles sends the box file and then the deploy keys.
func (r *run) pushFiles(ctx context.Context, ip, before, text string, live, send bool, keys [][]byte) error {
	if before == text {
		r.say("%s on %s unchanged", cibox.BoxCopy, r.name)
	} else {
		if err := r.write(ctx, ip, cibox.BoxCopy, "root", []byte(text), &before); err != nil {
			return err
		}
		r.say("%s on %s rewritten; its next set-up reads it", cibox.BoxCopy, r.name)
	}
	if !send {
		return nil
	}
	sent, err := r.pushDeployKeys(ctx, ip, live, keys)
	if err == nil {
		return nil
	}
	if before != text {
		sent = append([]string{"the box file"}, sent...)
	}
	if len(sent) == 0 {
		return err
	}
	return failf("%s. Already sent: %s. Run `box push` again for the rest",
		strings.TrimSuffix(err.Error(), "; nothing was changed"), strings.Join(sent, ", "))
}
