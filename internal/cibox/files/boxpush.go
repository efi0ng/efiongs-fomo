package files

import (
	"context"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// PushBox is `ci-box box push`: it sends this computer's box file to the central Droplet, only over the copy it just read.
// A box with no copy is not a central Droplet and is given none: the file would change what its set-up does.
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
	switch {
	case !there:
		return failf("%s has no box file, so it is not a central Droplet (`ci-box start` puts it there); nothing was written", r.name)
	case before == text:
		r.say("%s on %s unchanged", cibox.BoxCopy, r.name)
		return nil
	}
	if err := r.write(ctx, ip, cibox.BoxCopy, "root", []byte(text), &before); err != nil {
		return err
	}
	r.say("%s on %s rewritten; its next set-up reads it", cibox.BoxCopy, r.name)
	return nil
}
