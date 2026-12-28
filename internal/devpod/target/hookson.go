package target

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// hooksOn turns the Factory's git hooks on in the product's clone when its factory.toml has a [hooks] table, by the
// clone's own launcher, which is what the hooks themselves run.
func (q SetupRequest) hooksOn(ctx context.Context, l layout, p Product, change func(string)) error {
	dir := q.Remote.Target.Products[p.Repo]
	file, text, err := readProject(ctx, l, dir)
	if err != nil {
		return err
	}
	declared, err := repo.Declared(text)
	if err != nil {
		return fmt.Errorf("%s is not valid TOML (%v)", file, err)
	}
	if !declared {
		return nil
	}
	fomo := l.join(l.join(dir, launcher.BinDir), l.exe("fomo"))
	script := l.pathLines() + "\n" + podssh.Quote(fomo) + " hooks on " + podssh.Quote(dir)
	if l.win() {
		script = l.pathLines() + "\n& " + psQuote(fomo) + " hooks on " + psQuote(dir) + "\nexit $LASTEXITCODE"
	}
	out, err := l.r.Run(ctx, script, nil)
	if err != nil {
		return fmt.Errorf("the hooks could not be turned on (%v)", err)
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "hooks: already on "):
			q.Say(p.Repo + ": " + line)
		case strings.HasPrefix(line, "hooks: on "):
			change(p.Repo + ": " + line)
		}
	}
	return nil
}
