package reviewdesk

import (
	"context"
	"fmt"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// settingsFor is how long a repository's review settings are kept before they are read again: a change on its default
// branch is seen by then, and a pass makes no more calls for it than for its pull requests.
const settingsFor = 10 * time.Minute

type cached struct {
	answering prmarker.Answering
	at        time.Time
}

// Answering is what a repository's own review settings (its default branch's file) say of the exchange: the review job reads
// them the same way (prmarker.ReadAnswering), so the desk and the job never disagree. An error says why the repository cannot
// be answered.
func Answering(ctx context.Context, r *Repo, marks map[string]string) (prmarker.Answering, error) {
	text, err := within(ctx, func(ctx context.Context) (string, error) { return r.GitHub.DefaultBranchFile(ctx, r.Config) })
	if err != nil {
		return prmarker.Answering{}, fmt.Errorf("its review settings cannot be read: %w", err)
	}
	bot, err := within(ctx, func(ctx context.Context) (string, error) { return r.GitHub.BotLogin(ctx) })
	if err != nil {
		return prmarker.Answering{}, fmt.Errorf("the App's own login cannot be read: %w", err)
	}
	factory, _ := within(ctx, func(ctx context.Context) (string, error) { return r.GitHub.DefaultBranchFile(ctx, "factory.toml") }) // none: the settings give their own logins
	return prmarker.ReadAnswering(text, marks, bot, factory)
}

// settings are the repository's review settings, kept for settingsFor. A repository whose file cannot be read or does not
// list the App's own login is an error: the desk says it and passes the repository over.
func (d *Desk) settings(ctx context.Context, r *Repo) (prmarker.Answering, error) {
	if c, ok := d.known[r.Name]; ok && d.Now().Sub(c.at) < settingsFor {
		return c.answering, nil
	}
	a, err := Answering(ctx, r, d.Marks)
	if err != nil {
		return prmarker.Answering{}, err
	}
	d.known[r.Name] = cached{a, d.Now()}
	return a, nil
}
