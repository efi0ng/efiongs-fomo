package devpod

import (
	"context"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// hooksOnSeconds is how long `hooks on` of one clone may take: it may first download the tool.
const hooksOnSeconds = 120

// hooksOn turns the Factory's git hooks on in each clone whose factory.toml has a [hooks] table. It comes after every
// project's set-up, which may set or remove a git setting another's clone reads. It runs the clone's own launcher,
// which is what the hooks themselves run.
func (b *bringing) hooksOn(ctx context.Context) error {
	for _, clone := range b.hookRepos {
		fomo := clone + "/" + launcher.BinDir + "/fomo"
		if _, err := b.command(ctx, "turning the hooks on in "+clone, podssh.Quote(fomo)+" hooks on "+podssh.Quote(clone), b.limit(hooksOnSeconds)); err != nil {
			return err
		}
	}
	return nil
}
