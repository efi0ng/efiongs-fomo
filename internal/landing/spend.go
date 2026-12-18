package landing

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Spend is the cap of a run. Its ceiling is read from an owner-approved revision, never the working tree: the
// release tag when the checkout is exactly at one, else origin's target branch. So no pull request, and no run by
// hand in a worktree, can raise its own cap.
type Spend struct {
	e       Env
	target  string
	loaded  bool
	ceiling float64
	ref     string
}

// NewSpend is the cap for a run onto target.
func (e Env) NewSpend(target string) *Spend { return &Spend{e: e, target: target} }

func (s *Spend) read(ctx context.Context) {
	s.loaded = true
	s.ceiling = s.e.Settings.SpendDefault // unreadable: no raise
	s.ref = "origin/" + s.target
	if code, _ := s.e.git(ctx, s.e.Release, "describe", "--exact-match", "--match", s.e.Settings.ReleaseTags, "HEAD"); code == 0 {
		s.ref = "HEAD"
	}
	code, text := s.e.git(ctx, s.e.Release, "show", s.ref+":factory.toml")
	var doc struct {
		Landing struct {
			Default *float64 `toml:"spend_default"`
			Ceiling *float64 `toml:"spend_ceiling"`
		} `toml:"landing"`
	}
	if code != 0 || toml.Unmarshal([]byte(text), &doc) != nil || doc.Landing.Ceiling == nil {
		s.e.Say(fmt.Sprintf("No spend ceiling can be read from %s:factory.toml; a cap above its default is not taken.", s.ref))
		if doc.Landing.Default != nil && *doc.Landing.Default < s.ceiling {
			s.ceiling = *doc.Landing.Default
		}
		return
	}
	s.ceiling = *doc.Landing.Ceiling
}

// Take is the cap for the setting text: empty is the default (never above the ceiling); a value that is not a
// number of dollars from the floor to the ceiling is not taken, and the run says so.
func (s *Spend) Take(ctx context.Context, text string) float64 {
	if !s.loaded {
		s.read(ctx)
	}
	fallback := min(s.e.Settings.SpendDefault, s.ceiling)
	text = strings.TrimSpace(text)
	if text == "" {
		return fallback
	}
	if v, err := strconv.ParseFloat(text, 64); spendNum.MatchString(text) && err == nil && SpendFloor <= v && v <= s.ceiling {
		return v
	}
	s.e.Say(fmt.Sprintf("%s=%s is not a number of dollars from %.2f to %.2f; using %.2f.", s.e.Settings.SpendKey, text, SpendFloor, s.ceiling, fallback))
	return fallback
}
