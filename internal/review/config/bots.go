package config

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// Bots are the project's bots as its factory.toml names them in top-level keys: the session bot (dev_bot, dev_bot_id) and the
// App that posts the review marker (landing_bot).
type Bots struct {
	Dev     string
	DevID   int64
	Landing string
}

// Source gives the text of the project's factory.toml on its default branch, for the base branch the settings name; "" when
// the project has none there. The working tree's own file is never a source: a branch cannot change who counts.
type Source func(baseBranch string) (string, error)

// ReadBots reads the bots out of a factory.toml. The file holds every tool's tables, so only the three keys are read.
func ReadBots(text string) (Bots, error) {
	var doc struct {
		Dev     string `toml:"dev_bot"`
		DevID   int64  `toml:"dev_bot_id"`
		Landing string `toml:"landing_bot"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return Bots{}, fmt.Errorf("factory.toml: %w", err)
	}
	return Bots(doc), nil
}

// fill gives what the settings leave out: the commit author from the session bot, the counted logins (with a marker) from both.
func (c *Config) fill(b Bots) {
	if c.Git.AuthorName == "" && b.Dev != "" {
		c.Git.AuthorName = b.Dev
	}
	if c.Git.AuthorEmail == "" && b.Dev != "" && b.DevID > 0 {
		c.Git.AuthorEmail = fmt.Sprintf("%d+%s@users.noreply.github.com", b.DevID, b.Dev)
	}
	if c.GitHub.Marker != "" && len(c.GitHub.Logins) == 0 {
		c.GitHub.Logins = b.Logins()
	}
}

// Logins are the bots whose review comments count: the session bot and the landing bot, those the file names.
func (b Bots) Logins() []string {
	var logins []string
	for _, l := range []string{b.Dev, b.Landing} {
		if strings.TrimSpace(l) != "" {
			logins = append(logins, l)
		}
	}
	return logins
}

func (c Config) needsBots() bool {
	return c.Git.AuthorName == "" || c.Git.AuthorEmail == "" || (c.GitHub.Marker != "" && len(c.GitHub.Logins) == 0)
}
