package reviewdesk

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/review/prmarker"
)

// settingsFor is how long a repository's review settings are kept before they are read again: a change on its default
// branch is seen by then, and a pass makes no more calls for it than for its pull requests.
const settingsFor = 10 * time.Minute

// Settings are what a repository's own review settings (its default branch's file) say of the exchange.
type Settings struct {
	Marker   string
	Service  string   // the App's own bot login: the only one that answers
	Sessions []string // the other logins: the only ones whose requests count
}

func (s Settings) answering() prmarker.Answering {
	return prmarker.Answering{Name: s.Marker, Service: s.Service, Sessions: s.Sessions}
}

type cached struct {
	settings Settings
	at       time.Time
}

// settings are the repository's review settings, kept for settingsFor. A repository whose file cannot be read or does not
// list the App's own login is an error: the desk says it and passes the repository over.
func (d *Desk) settings(ctx context.Context, r *Repo) (Settings, error) {
	if c, ok := d.known[r.Name]; ok && d.Now().Sub(c.at) < settingsFor {
		return c.settings, nil
	}
	text, err := within(ctx, func(ctx context.Context) (string, error) { return r.GitHub.DefaultBranchFile(ctx, r.Config) })
	if err != nil {
		return Settings{}, fmt.Errorf("its review settings cannot be read: %w", err)
	}
	var file struct {
		GitHub struct {
			Marker string   `toml:"marker"`
			Logins []string `toml:"logins"`
		} `toml:"github"`
	}
	if _, err := toml.Decode(text, &file); err != nil || strings.TrimSpace(file.GitHub.Marker) == "" || len(file.GitHub.Logins) == 0 {
		return Settings{}, fmt.Errorf("its review settings have no [github] marker and logins")
	}
	bot, err := within(ctx, func(ctx context.Context) (string, error) { return r.GitHub.BotLogin(ctx) })
	if err != nil {
		return Settings{}, fmt.Errorf("the App's own login cannot be read: %w", err)
	}
	if !slices.Contains(file.GitHub.Logins, bot) {
		return Settings{}, fmt.Errorf("its review settings do not list the App's own login %s, so it answers nothing", bot)
	}
	s := Settings{Marker: file.GitHub.Marker, Service: bot}
	for _, login := range file.GitHub.Logins {
		if login != bot {
			s.Sessions = append(s.Sessions, login)
		}
	}
	d.known[r.Name] = cached{s, d.Now()}
	return s, nil
}
