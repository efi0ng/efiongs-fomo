package start

import (
	"context"
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// What a start does differently for a central Droplet: it takes no code of a product. The box is given its box file,
// and the Factory's release sets it up from that.

// centralOptions are the options with the box file's region, "" for one not given; refusal is why they cannot be a central start's.
func centralOptions(box *cibox.Box, o Options) (Options, string) {
	if o.Ref != "" || o.Target != "" {
		return o, "--ref and --target are for a product's box; a central Droplet runs the Factory's release."
	}
	if o.Region == "" {
		o.Region = box.Central.Droplet.Region
	}
	return o, ""
}

// putBoxFile gives a central Droplet its copy of the box file, root's alone: the only settings its set-up reads.
func (r *run) putBoxFile(ctx context.Context) error {
	return r.put(ctx, cibox.BoxCopy, []byte(r.d.Box.Central.Text), 0o600)
}

// centralSetUpCommand runs the set-up of the Factory's release on the box, or a trial's own program when one was sent.
func centralSetUpCommand(box *cibox.Box, trial bool) string {
	args := " set-up"
	if trial {
		args += " --trial"
	}
	program := remote.Quote(trialProgram)
	return "mkdir -p " + remote.Quote(box.Folders.App) + " && cd " + remote.Quote(box.Folders.App) + " && if [ -x " + program + " ]; then " +
		program + args + "; else " + remote.Quote(path.Join(box.Folders.App, ".fomo-bin", "fomo")) + " ci-box" + args + "; fi"
}
